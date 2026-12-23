package gfserver

import (
	"os"
	"path/filepath"

	"aisuan/internal/contract"
)

// seed 在库为空时写入演示种子数据，让重设计的前端在无真实被测机上报时也能直观展示。
// 仅在 --seed 开启且节点表为空时执行，不会覆盖已有真实数据。
func (s *Server) seed() {
	nodes, err := s.store.ListNodes()
	if err != nil {
		s.logf("warning", "seed", "读取节点失败，跳过种子数据：%v", err)
		return
	}
	if len(nodes) > 0 {
		return
	}

	type seedNode struct {
		id, hostname, os string
		ips              []string
	}
	seedNodes := []seedNode{
		{"srv-gpu-001", "gpu-node-a01", "Ubuntu 22.04.3 LTS", []string{"10.10.0.11"}},
		{"srv-gpu-002", "gpu-node-a02", "Ubuntu 22.04.3 LTS", []string{"10.10.0.12"}},
		{"srv-gpu-003", "gpu-node-a03", "Ubuntu 24.04 LTS", []string{"10.10.0.13"}},
		{"srv-cpu-001", "cpu-node-b01", "Rocky Linux 9.2", []string{"10.10.0.21"}},
		{"srv-stor-001", "stor-node-c01", "Debian 12", []string{"10.10.0.31"}},
	}
	for _, n := range seedNodes {
		if err := s.store.UpsertNode(contract.NodeReport{
			MachineID: n.id, Hostname: n.hostname, IPs: n.ips, OS: n.os,
		}); err != nil {
			s.logf("warning", "seed", "写入节点 %s 失败：%v", n.id, err)
			continue
		}
	}

	s.seedExec()
	s.seedReports()
	s.logf("success", "seed", "已写入演示数据：%d 台节点、若干执行记录与报告（仅用于界面展示）", len(seedNodes))
}

func (s *Server) seedExec() {
	type ex struct {
		id, cmd        string
		code           int
		out, errText   string
		ms             int64
	}
	list := []ex{
		{"srv-gpu-001", "nvidia-smi --query-gpu=name,memory.total --format=csv", 0,
			"NVIDIA H800, 81559 MiB\nNVIDIA H800, 81559 MiB\n", "", 320},
		{"srv-gpu-001", "dmesg -T | grep -i 'ecc\\|edac'", 1,
			"", "grep: 无匹配项", 95},
		{"srv-gpu-002", "df -h /data", 0,
			"Filesystem      Size  Used Avail Use% Mounted on\n/dev/nvme0n1p2  7.0T  1.2T  5.8T  18% /data\n", "", 45},
		{"srv-cpu-001", "nvbandwidth -t host_to_device_memcpy", 0,
			"host_to_device_memcpy: 25.1 GB/s\n", "", 2150},
	}
	for _, e := range list {
		if _, err := s.store.SaveExecResult(e.id, e.cmd, e.code, e.out, e.errText, e.ms); err != nil {
			s.logf("warning", "seed", "写入执行记录失败：%v", err)
		}
	}
}

func (s *Server) seedReports() {
	type rep struct {
		id, filename string
		size         int64
		manifest     string
	}
	list := []rep{
		{"srv-gpu-001", "srv-gpu-001_20251222_collect.json", 2516582,
			`{"schema_version":"1.0","mode":"real","device":{"identity":"srv-gpu-001","hostname":"gpu-node-a01","os":"Ubuntu 22.04.3 LTS"},"modules":{"gpu":{"status":"ok"},"memory":{"status":"ok"},"disk":{"status":"ok"}}}`},
		{"srv-gpu-002", "srv-gpu-002_20251221_collect.json", 2411725,
			`{"schema_version":"1.0","mode":"real","device":{"identity":"srv-gpu-002","hostname":"gpu-node-a02","os":"Ubuntu 22.04.3 LTS"},"modules":{"gpu":{"status":"ok"},"memory":{"status":"ok"}}}`},
		{"srv-cpu-001", "srv-cpu-001_20251220_collect.json", 1153434,
			`{"schema_version":"1.0","mode":"real","device":{"identity":"srv-cpu-001","hostname":"cpu-node-b01","os":"Rocky Linux 9.2"},"modules":{"cpu":{"status":"ok"},"memory":{"status":"ok"}}}`},
	}
	dir := s.store.ReportsDir()
	for _, rp := range list {
		// 写入一个占位归档文件，保证下载端点可演示。
		path := filepath.Join(dir, rp.filename)
		if err := os.WriteFile(path, []byte(rp.manifest+"\n"), 0o600); err != nil {
			s.logf("warning", "seed", "写入报告占位文件失败：%v", err)
		}
		if _, err := s.store.SaveReport(rp.id, rp.filename, rp.size, []byte(rp.manifest), path); err != nil {
			s.logf("warning", "seed", "写入报告元数据失败：%v", err)
		}
	}
}
