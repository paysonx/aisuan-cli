package gfserver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aisuan/internal/contract"
)

// seed 在库为空时写入演示种子数据，让重设计的前端在无真实被测机上报时也能直观展示。
// 仅在 --seed 开启且节点表为空时执行，不会覆盖已有真实数据；所有时间相对 s.now()
// 计算，保证演示数据始终落在新鲜的时间窗口内。
func (s *Server) seed() {
	nodes, err := s.store.ListNodes()
	if err != nil {
		s.logf("warning", "seed", "读取节点失败，跳过种子数据：%v", err)
		return
	}
	if len(nodes) > 0 {
		return
	}

	now := s.now()

	type seedNode struct {
		id, hostname, os, ip string
		age                  time.Duration
	}
	seedNodes := []seedNode{
		{"srv-gpu-001", "gpu-node-a01", "Ubuntu 22.04.3 LTS", "10.10.0.11", 15 * time.Second},
		{"srv-gpu-002", "gpu-node-a02", "Ubuntu 22.04.3 LTS", "10.10.0.12", 10 * time.Second},
		{"srv-gpu-003", "gpu-node-a03", "Ubuntu 24.04 LTS", "10.10.0.13", 25 * time.Second},
		{"srv-cpu-001", "cpu-node-b01", "Rocky Linux 9.2", "10.10.0.21", 5 * time.Second},
		{"srv-cpu-002", "cpu-node-b02", "Rocky Linux 9.2", "10.10.0.22", 20 * time.Second},
		{"srv-stor-001", "stor-node-c01", "Debian 12", "10.10.0.31", 30 * time.Second},
		// 30 天未上报：即使在线窗口调到 7 天上限也保持离线。
		{"srv-edge-001", "edge-node-d01", "openEuler 22.03 LTS", "10.10.0.41", 30 * 24 * time.Hour},
	}
	nodeCount := 0
	for _, n := range seedNodes {
		if err := s.store.UpsertNodeAt(contract.NodeReport{
			MachineID: n.id, Hostname: n.hostname, IPs: []string{n.ip}, OS: n.os,
		}, now.Add(-n.age)); err != nil {
			s.logf("warning", "seed", "写入节点 %s 失败：%v", n.id, err)
			continue
		}
		nodeCount++
	}

	execCount := s.seedExec(now)
	reportCount := s.seedReports(now)
	s.logf("success", "seed", "已写入演示数据：%d 台节点、%d 条执行记录、%d 份报告（仅用于界面展示）",
		nodeCount, execCount, reportCount)
}

// seedExec 写入近 7 天、每天 3 条执行记录（共 21 条，其中 3 条失败）。
func (s *Server) seedExec(now time.Time) int {
	type ex struct {
		day, slot      int
		machineID, cmd string
		exitCode       int
		stdout, stderr string
		durationMs     int64
	}
	list := []ex{
		// offset 0：srv-gpu-003 的驱动异常失败。
		{0, 0, "srv-gpu-001", "nvidia-smi --query-gpu=name,memory.total --format=csv", 0,
			"NVIDIA H800, 81559 MiB\nNVIDIA H800, 81559 MiB\n", "", 320},
		{0, 1, "srv-gpu-002", "nvbandwidth -t host_to_device_memcpy", 0,
			"host_to_device_memcpy: 25.1 GB/s\n", "", 2150},
		{0, 2, "srv-gpu-003", "nvidia-smi --query-gpu=name,memory.total --format=csv", 1,
			"", "NVIDIA-SMI has failed because it couldn't communicate with the NVIDIA driver.\n", 145},

		// offset 1
		{1, 0, "srv-cpu-001", "lscpu", 0,
			"Architecture: x86_64\nCPU(s): 64\nModel name: Intel(R) Xeon(R) Platinum 8480+\n", "", 85},
		{1, 1, "srv-cpu-002", "free -h", 0,
			"               total        used        free      shared  buff/cache   available\nMem:           512Gi       124Gi       318Gi       1.0Gi        69Gi       351Gi\n", "", 42},
		{1, 2, "srv-stor-001", "df -h /data", 0,
			"Filesystem      Size  Used Avail Use% Mounted on\n/dev/sdb1        14T  7.2T  6.3T  54% /data\n", "", 58},

		// offset 2
		{2, 0, "srv-gpu-001", "dmesg -T | tail -n 20", 0,
			"[Mon Dec 21 08:12:03 2026] NVRM: loading NVIDIA UNIX x86_64 Kernel Module 550.54.15\n", "", 110},
		{2, 1, "srv-stor-001", "smartctl -H /dev/sdb", 0,
			"SMART overall-health self-assessment test result: PASSED\n", "", 96},
		{2, 2, "srv-cpu-001", "systemctl status aisuan-agent --no-pager", 0,
			"● aisuan-agent.service - AISUAN Agent\n   Active: active (running)\n", "", 67},

		// offset 3：srv-gpu-002 的 ECC 关键词检查无匹配，grep 以退出码 1 结束。
		{3, 0, "srv-gpu-002", "dmesg -T | grep -i 'ecc\\|edac'", 1,
			"", "grep: 无匹配项\n", 95},
		{3, 1, "srv-cpu-002", "ipmitool sdr type Temperature", 0,
			"CPU1 Temp        | 0x01 | ok | 48 degrees C\nCPU2 Temp        | 0x02 | ok | 46 degrees C\n", "", 180},
		{3, 2, "srv-gpu-003", "nvidia-smi --query-gpu=utilization.gpu --format=csv,noheader", 0,
			"37 %\n42 %\n", "", 124},

		// offset 4
		{4, 0, "srv-gpu-001", "nvbandwidth -t device_to_host_memcpy", 0,
			"device_to_host_memcpy: 24.6 GB/s\n", "", 2090},
		{4, 1, "srv-stor-001", "df -h /data", 0,
			"Filesystem      Size  Used Avail Use% Mounted on\n/dev/sdb1        14T  7.2T  6.3T  54% /data\n", "", 55},
		{4, 2, "srv-cpu-001", "free -h", 0,
			"               total        used        free      shared  buff/cache   available\nMem:           512Gi       120Gi       322Gi       1.0Gi        69Gi       355Gi\n", "", 40},

		// offset 5：srv-cpu-002 上采集代理服务不存在。
		{5, 0, "srv-cpu-002", "systemctl status aisuan-agent --no-pager", 3,
			"", "Unit aisuan-agent.service could not be found.\n", 63},
		{5, 1, "srv-gpu-002", "nvidia-smi --query-gpu=name,memory.total --format=csv", 0,
			"NVIDIA H800, 81559 MiB\nNVIDIA H800, 81559 MiB\n", "", 300},
		{5, 2, "srv-gpu-003", "dmesg -T | tail -n 20", 0,
			"[Sat Dec 19 21:40:17 2026] NVRM: loading NVIDIA UNIX x86_64 Kernel Module 550.54.15\n", "", 105},

		// offset 6
		{6, 0, "srv-cpu-001", "ipmitool sdr type Temperature", 0,
			"CPU1 Temp        | 0x01 | ok | 47 degrees C\nCPU2 Temp        | 0x02 | ok | 45 degrees C\n", "", 190},
		{6, 1, "srv-stor-001", "smartctl -H /dev/sdb", 0,
			"SMART overall-health self-assessment test result: PASSED\n", "", 92},
		{6, 2, "srv-cpu-002", "lscpu", 0,
			"Architecture: x86_64\nCPU(s): 64\nModel name: Intel(R) Xeon(R) Platinum 8480+\n", "", 83},
	}
	count := 0
	for _, e := range list {
		at := now.AddDate(0, 0, -e.day).Add(-time.Duration(e.slot+1) * 37 * time.Minute)
		if _, err := s.store.SaveExecResultAt(e.machineID, e.cmd, e.exitCode, e.stdout, e.stderr, e.durationMs, at); err != nil {
			s.logf("warning", "seed", "写入执行记录失败：%v", err)
			continue
		}
		count++
	}
	return count
}

// seedModules 描述一份报告中各采集模块的状态。
type seedModules struct {
	GPU    seedModule `json:"gpu"`
	Memory seedModule `json:"memory"`
	Disk   seedModule `json:"disk"`
	CPU    seedModule `json:"cpu"`
}

type seedModule struct {
	Status string `json:"status"`
}

type seedManifestDevice struct {
	Identity string `json:"identity"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
}

type seedManifest struct {
	SchemaVersion string             `json:"schema_version"`
	Mode          string             `json:"mode"`
	Device        seedManifestDevice `json:"device"`
	Modules       seedModules        `json:"modules"`
}

func seedOK() seedModule      { return seedModule{Status: "ok"} }
func seedMissing() seedModule { return seedModule{Status: "missing"} }

// seedReports 写入近 6 天每天 1 份报告，并生成对应的占位归档文件。
func (s *Server) seedReports(now time.Time) int {
	type rep struct {
		day                 int
		machineID, hostname string
		os                  string
		size                int64
		modules             seedModules
	}
	list := []rep{
		{0, "srv-gpu-001", "gpu-node-a01", "Ubuntu 22.04.3 LTS", 2516582,
			seedModules{seedOK(), seedOK(), seedOK(), seedOK()}},
		{1, "srv-gpu-002", "gpu-node-a02", "Ubuntu 22.04.3 LTS", 2411725,
			seedModules{seedOK(), seedOK(), seedOK(), seedMissing()}},
		{2, "srv-gpu-003", "gpu-node-a03", "Ubuntu 24.04 LTS", 1887436,
			seedModules{seedOK(), seedOK(), seedMissing(), seedOK()}},
		{3, "srv-cpu-001", "cpu-node-b01", "Rocky Linux 9.2", 1468006,
			seedModules{seedMissing(), seedOK(), seedOK(), seedOK()}},
		{4, "srv-cpu-002", "cpu-node-b02", "Rocky Linux 9.2", 1258291,
			seedModules{seedMissing(), seedOK(), seedOK(), seedOK()}},
		{5, "srv-stor-001", "stor-node-c01", "Debian 12", 1153434,
			seedModules{seedMissing(), seedOK(), seedOK(), seedOK()}},
	}
	dir := s.store.ReportsDir()
	count := 0
	for _, rp := range list {
		at := now.AddDate(0, 0, -rp.day)
		raw, err := json.Marshal(seedManifest{
			SchemaVersion: "1.0",
			Mode:          "real",
			Device:        seedManifestDevice{Identity: rp.machineID, Hostname: rp.hostname, OS: rp.os},
			Modules:       rp.modules,
		})
		if err != nil {
			s.logf("warning", "seed", "序列化报告 manifest 失败：%v", err)
			continue
		}
		filename := fmt.Sprintf("%s_%s_collect.json", rp.machineID, at.Format("20060102"))
		path, err := filepath.Abs(filepath.Join(dir, filename))
		if err != nil {
			s.logf("warning", "seed", "解析报告归档路径失败：%v", err)
			continue
		}
		// 写入一个占位归档文件，保证下载端点可演示；内容与 manifest 一致。
		if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
			s.logf("warning", "seed", "写入报告占位文件失败：%v", err)
			continue
		}
		if err := os.Chmod(path, 0o600); err != nil {
			s.logf("warning", "seed", "设置报告归档权限失败：%v", err)
		}
		if _, err := s.store.SaveReportAt(rp.machineID, filename, rp.size, raw, path, at); err != nil {
			s.logf("warning", "seed", "写入报告元数据失败：%v", err)
			_ = os.Remove(path)
			continue
		}
		count++
	}
	return count
}
