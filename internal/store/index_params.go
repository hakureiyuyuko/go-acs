package store

// IndexExtras 返回首页设备行需要的一小撮参数（WAN 服务/状态、LAN 口、MAC、运行时长、PON）。
//
// 为什么不直接把每台设备的全部参数读出来：真机一台就有 3000~4500 个参数，
// 首页上几十台设备会读爆。这里只按名字挑十来个字段，一次查询搞定。
func (s *Store) IndexExtras() (map[int64][]Param, error) {
	rows, err := s.db.Query(`SELECT device_id, name, value, value_type, writable FROM device_params
		WHERE lower(name) LIKE '%.x_hw_servicelist'
		   OR lower(name) LIKE '%.wanipconnection.%.name'
		   OR lower(name) LIKE '%.wanpppconnection.%.name'
		   OR lower(name) LIKE '%.wanipconnection.%.connectionstatus'
		   OR lower(name) LIKE '%.wanpppconnection.%.connectionstatus'
		   OR lower(name) LIKE '%.lanethernetinterfaceconfig.%.name'
		   OR lower(name) LIKE '%.lanethernetinterfaceconfig.%.status'
		   OR lower(name) LIKE '%.lanethernetinterfaceconfig.1.macaddress'
		   OR lower(name) LIKE '%.deviceinfo.uptime'
		   OR lower(name) LIKE '%.downstreammaxrate'
		   OR lower(name) LIKE '%.upstreammaxrate'
		   OR lower(name) LIKE '%.standardused'
		   OR lower(name) LIKE '%.x_hw_apdevice.%.serialnumber'
		   OR lower(name) LIKE '%.x_gponinterafceconfig.%'
		   OR lower(name) LIKE '%.x_cu_wanedgeontponinterfaceconfig.%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Param{}
	for rows.Next() {
		var id int64
		var p Param
		if err := rows.Scan(&id, &p.Name, &p.Value, &p.ValueType, &p.Writable); err != nil {
			return nil, err
		}
		out[id] = append(out[id], p)
	}
	return out, rows.Err()
}
