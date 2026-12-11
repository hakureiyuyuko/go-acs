package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Param 是设备上的一个参数节点。
type Param struct {
	Name      string
	Value     string
	ValueType string
	Writable  bool
	Source    string // inform / getvalues / getnames / set 等，便于排查值从哪来
	UpdatedAt time.Time
}

// UpsertParams 批量写参数。
//
// writable 用 OR 合并：Inform 里的参数不带可写信息，不能把
// GetParameterNames 已经探到的 writable=true 给覆盖掉。
func (s *Store) UpsertParams(deviceID int64, params []Param, source string) error {
	if len(params) == 0 {
		return nil
	}
	now := ts(time.Now())

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO device_params
		(device_id, name, value, value_type, writable, source, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (device_id, name) DO UPDATE SET
			-- 【重要】名字枚举（source='getnames'）本身**不带值**，所以它不能改动
			-- value / value_type，也不该刷「采集时间」—— 它只是记录“这个参数存在、可不可写”。
			-- 踩过的坑：浏览参数树（根级 GetParameterNames）把已有的参数值全刷成了空串，
			-- 界面上设备详情页瞬间“没有数据了”，而设备那边其实一切正常。
			value      = CASE WHEN excluded.source = 'getnames'
			                  THEN device_params.value ELSE excluded.value END,
			value_type = CASE WHEN excluded.source = 'getnames'
			                  THEN device_params.value_type ELSE excluded.value_type END,
			writable   = MAX(device_params.writable, excluded.writable),
			source     = CASE WHEN excluded.source = 'getnames' AND device_params.source = 'getvalues'
			                  THEN device_params.source ELSE excluded.source END,
			updated_at = CASE WHEN excluded.source = 'getnames'
			                  THEN device_params.updated_at ELSE excluded.updated_at END`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range params {
		if p.Name == "" {
			continue
		}
		t := p.ValueType
		if t == "" {
			t = "string"
		}
		wr := 0
		if p.Writable {
			wr = 1
		}
		if _, err := stmt.Exec(deviceID, p.Name, p.Value, t, wr, source, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetParam 取单个参数。
func (s *Store) GetParam(deviceID int64, name string) (Param, bool, error) {
	row := s.db.QueryRow(`SELECT name, value, value_type, writable, source, updated_at
		FROM device_params WHERE device_id = ? AND name = ?`, deviceID, name)
	var p Param
	var wr int
	var upd string
	err := row.Scan(&p.Name, &p.Value, &p.ValueType, &wr, &p.Source, &upd)
	if errors.Is(err, sql.ErrNoRows) {
		return Param{}, false, nil
	}
	if err != nil {
		return Param{}, false, err
	}
	p.Writable = wr == 1
	p.UpdatedAt = parseTS(upd)
	return p, true, nil
}

// ListParams 返回一台设备的全部参数（按名字排序）。
func (s *Store) ListParams(deviceID int64) ([]Param, error) {
	rows, err := s.db.Query(`SELECT name, value, value_type, writable, source, updated_at
		FROM device_params WHERE device_id = ? ORDER BY name`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Param
	for rows.Next() {
		var p Param
		var wr int
		var upd string
		if err := rows.Scan(&p.Name, &p.Value, &p.ValueType, &wr, &p.Source, &upd); err != nil {
			return nil, err
		}
		p.Writable = wr == 1
		p.UpdatedAt = parseTS(upd)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountParams 数一台设备有多少参数。
func (s *Store) CountParams(deviceID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM device_params WHERE device_id = ?`, deviceID).Scan(&n)
	return n, err
}

// HasParamPrefix 判断某前缀（如 "Device.DeviceInfo."）下是否已有参数。
// 用于决定要不要自动去取「最基本的设备信息」。
func (s *Store) HasParamPrefix(deviceID int64, prefix string) (bool, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM device_params WHERE device_id = ? AND name LIKE ? || '%' LIMIT 1`,
		deviceID, prefix).Scan(&n)
	return n > 0, err
}

// HasObjectNodes 判断库里是否已经存过对象节点（名字以 "." 结尾）。
//
// 用于「能力探测只做一次」：顶层对象节点只会在 next_level 枚举时产生，
// 有就说明已经探测过了，不必每轮 BOOTSTRAP 都再探一次。
func (s *Store) HasObjectNodes(deviceID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM device_params
		WHERE device_id = ? AND name LIKE '%.' LIMIT 1`, deviceID).Scan(&n)
	return n > 0, err
}

// WifiParams 一次性取出**所有设备**的无线相关参数，按 device_id 分组。
//
// 看板要展示每台设备的 2.4G/5G 概况，逐设备查参数会变成 N+1 查询，
// 所以这里一条 SQL 拿全（数据量小时完全够用；设备规模很大时应换成物化视图或
// 单独一张 wifi_summary 表，见 NFR-3）。
// WifiParams 取全库无线参数，按 device_id 分组。
//
// 只做这一件事的调用点用这个；列表页要同时用无线概况与光功率，
// 走 SummaryParams（同一条扫描里一起拿，省一次全表筛）。
func (s *Store) WifiParams() (map[int64][]Param, error) {
	wifi, _, err := s.SummaryParams()
	return wifi, err
}

// SummaryParams 一次取出「列表页要用的两类参数」：无线概况 + 主机光功率。
//
// 为什么合并在一条查询里：两者都只能靠**名字子串**筛（参数名各家不一样，
// 没法用索引），而设备列表页 5 秒就会自己刷一次 —— 分成两条查询等于把这个
// 开销翻倍。分类交给调用方（wifi 走 WifiOverview，光功率走 hostOpticalFrom）。
func (s *Store) SummaryParams() (wifi, optical map[int64][]Param, err error) {
	rows, err := s.db.Query(`SELECT device_id, name, value, value_type, writable, source, updated_at
		FROM device_params
		WHERE name LIKE '%WLANConfiguration.%'
		   OR name LIKE '%WiFi.Radio.%'
		   OR name LIKE '%WiFi.SSID.%'
		   OR name LIKE '%WiFi.AccessPoint.%'
		   OR lower(name) LIKE '%.rxpower'
		   OR lower(name) LIKE '%.txpower'
		   OR lower(name) LIKE '%.rxpowerdbm'
		   OR lower(name) LIKE '%.txpowerdbm'
		   OR lower(name) LIKE '%.rx_power'
		   OR lower(name) LIKE '%.tx_power'
		   OR lower(name) LIKE '%.opticalrxpower'
		   OR lower(name) LIKE '%.opticaltxpower'
		   OR lower(name) LIKE '%.rxopticalpower'
		   OR lower(name) LIKE '%.txopticalpower'
		   OR lower(name) LIKE '%.opticalpowerrx'
		   OR lower(name) LIKE '%.opticalpowertx'
		   OR lower(name) LIKE '%.x_hw_rxpower'
		   OR lower(name) LIKE '%.x_hw_txpower'
		   OR lower(name) LIKE '%.x_hw_rxpowerdbm'
		   OR lower(name) LIKE '%.x_hw_txpowerdbm'
		   OR lower(name) LIKE '%.receivepower'
		ORDER BY device_id, name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	wifi = map[int64][]Param{}
	optical = map[int64][]Param{}
	for rows.Next() {
		var devID int64
		var p Param
		var wr int
		var upd string
		if err := rows.Scan(&devID, &p.Name, &p.Value, &p.ValueType, &wr, &p.Source, &upd); err != nil {
			return nil, nil, err
		}
		p.Writable = wr == 1
		p.UpdatedAt = parseTS(upd)
		if isOpticalName(p.Name) {
			optical[devID] = append(optical[devID], p)
			continue
		}
		wifi[devID] = append(wifi[devID], p)
	}
	return wifi, optical, rows.Err()
}

// isOpticalName 判断参数名是不是「像光功率」的（跟 internal/cwmp 的
// opticalLeafSuffixes、web.opticalField 同一口径，改一边记得改另一边）。
func isOpticalName(name string) bool {
	low := strings.ToLower(name)
	for _, suf := range opticalNameSuffixes {
		if strings.HasSuffix(low, suf) {
			return true
		}
	}
	return false
}

// opticalNameSuffixes 与 cwmp.opticalLeafSuffixes 对应（那边用于枚举取值，这里用于筛选）。
var opticalNameSuffixes = []string{
	".rxpower", ".txpower",
	".rxpowerdbm", ".txpowerdbm",
	".rx_power", ".tx_power",
	".opticalrxpower", ".opticaltxpower",
	".rxopticalpower", ".txopticalpower",
	".opticalpowerrx", ".opticalpowertx",
	".x_hw_rxpower", ".x_hw_txpower",
	".x_hw_rxpowerdbm", ".x_hw_txpowerdbm",
	".receivepower",
}

// paramCounts 一次性取出每个设备的参数个数，避免列表页 N+1 查询。
func (s *Store) paramCounts() (map[int64]int, error) {
	rows, err := s.db.Query(`SELECT device_id, COUNT(*) FROM device_params GROUP BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// DeleteStaleInstances 删除 prefix 下「实例号不在 keep 里」的残留参数，返回删掉的行数。
//
// 背景：设备会**整个删掉对象实例**（真机实测：关掉 MLO 后
// `LANDevice.1.WLANConfiguration.2/.3` 直接消失，枚举里只剩 1/5）。我们只做 upsert、
// 从不删除，面板就会永远显示旧值 —— SSID 还叫 MLO、开关还显示「开」，看起来像"没刷新"。
//
// prefix 要带结尾的点（如 `InternetGatewayDevice.LANDevice.1.WLANConfiguration.`），
// keep 是设备这次枚举里真实存在的实例号。只删 `<prefix><实例号>.` 这些行，
// 不会动其它层级、也不会动非数字的节点。
func (s *Store) DeleteStaleInstances(deviceID int64, prefix string, keep map[string]bool) (int, error) {
	if !strings.HasSuffix(prefix, ".") {
		prefix += "."
	}
	rows, err := s.db.Query(
		`SELECT name FROM device_params WHERE device_id = ? AND lower(name) LIKE lower(?)`,
		deviceID, prefix+"%")
	if err != nil {
		return 0, err
	}
	stale := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if len(name) <= len(prefix) {
			continue
		}
		rest := name[len(prefix):]
		i := strings.IndexByte(rest, '.')
		if i <= 0 {
			continue
		}
		inst := rest[:i]
		if !allDigits(inst) || keep[inst] {
			continue
		}
		stale[inst] = true
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	deleted := 0
	for inst := range stale {
		res, err := s.db.Exec(
			`DELETE FROM device_params WHERE device_id = ? AND lower(name) LIKE lower(?)`,
			deviceID, prefix+inst+".%")
		if err != nil {
			return deleted, err
		}
		if n, err := res.RowsAffected(); err == nil {
			deleted += int(n)
		}
	}
	return deleted, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// DeleteParamsPrefix 直接删掉某个对象前缀下的本地参数（设备已经删除该对象时用）。
// 返回删掉的行数。prefix 需带结尾的点，大小写不敏感。
func (s *Store) DeleteParamsPrefix(deviceID int64, prefix string) (int, error) {
	if !strings.HasSuffix(prefix, ".") {
		prefix += "."
	}
	res, err := s.db.Exec(
		`DELETE FROM device_params WHERE device_id = ? AND lower(name) LIKE lower(?)`,
		deviceID, prefix+"%")
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
