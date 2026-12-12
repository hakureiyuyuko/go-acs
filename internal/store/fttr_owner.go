package store

import (
	"regexp"
	"strconv"
	"strings"
)

var apInstRe = regexp.MustCompile(`(?i)x_hw_apdevice\.(\d+)\.`)

// FttrOwnership 给一批子机序列号判断「归哪台主机」。
//
// 为什么不能只看“谁上报了它”：FTTR 组网里边缘设备也会上报同一批子机（同 SN / MAC），
// 两台主机都会报。但子机的 WiFi 是**从真正的主机同步**下来的 ——
// 子机的 SSID 会和它主人的主机 SSID 一致，和别的主机（比如另一套 SSID）对不上。
//
// 规则：对每个上报它的主机，算「主机 SSID ∩ 子机 SSID」的命中数；
// 取命中最多的一台（并列取最早纳管的）；全都命中 0 时退回最早纳管的那台。
func (s *Store) FttrOwnership(serials []string) (map[string]int64, error) {
	out := map[string]int64{}
	want := map[string]bool{}
	for _, x := range serials {
		if v := strings.TrimSpace(x); v != "" {
			want[v] = true
		}
	}
	if len(want) == 0 {
		return out, nil
	}

	// 1) 哪些设备上报了这个序列号（以及对应 AP 实例）
	type ref struct {
		device int64
		inst   int
	}
	refs := map[string][]ref{}
	args := make([]any, 0, len(want))
	for v := range want {
		args = append(args, v)
	}
	rows, err := s.db.Query(
		`SELECT device_id, name, value FROM device_params
		 WHERE lower(name) LIKE '%.x_hw_apdevice.%.serialnumber' AND value IN (?`+
			strings.Repeat(",?", len(args)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dev int64
		var name, val string
		if err := rows.Scan(&dev, &name, &val); err != nil {
			rows.Close()
			return nil, err
		}
		m := apInstRe.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		inst, _ := strconv.Atoi(m[1])
		refs[val] = append(refs[val], ref{dev, inst})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return out, nil
	}

	// 2) 每台主机的 SSID
	hostSSID := map[int64]map[string]bool{}
	rows, err = s.db.Query(`SELECT device_id, value FROM device_params
		WHERE lower(name) LIKE '%.landevice.1.wlanconfiguration.%.ssid' AND value <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dev int64
		var v string
		if err := rows.Scan(&dev, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if hostSSID[dev] == nil {
			hostSSID[dev] = map[string]bool{}
		}
		hostSSID[dev][strings.TrimSpace(v)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 3) 每台设备上该实例的子机 SSID
	type devInst struct {
		device int64
		inst   int
	}
	subSSID := map[devInst]map[string]bool{}
	rows, err = s.db.Query(`SELECT device_id, name, value FROM device_params
		WHERE lower(name) LIKE '%.x_hw_apdevice.%.wlanconfiguration.%.ssid' AND value <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dev int64
		var name, v string
		if err := rows.Scan(&dev, &name, &v); err != nil {
			rows.Close()
			return nil, err
		}
		m := apInstRe.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		inst, _ := strconv.Atoi(m[1])
		k := devInst{dev, inst}
		if subSSID[k] == nil {
			subSSID[k] = map[string]bool{}
		}
		subSSID[k][strings.TrimSpace(v)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 4) 逐个序列号挑归属
	for sn, rs := range refs {
		bestID := int64(0)
		bestScore := -1
		for _, r := range rs {
			score := 0
			for ssid := range subSSID[devInst{r.device, r.inst}] {
				if hostSSID[r.device][ssid] {
					score++
				}
			}
			if score > bestScore || (score == bestScore && (bestID == 0 || r.device < bestID)) {
				bestScore, bestID = score, r.device
			}
		}
		if bestID != 0 {
			out[sn] = bestID
		}
	}
	return out, nil
}
