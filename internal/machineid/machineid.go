// Package machineid 解析本机唯一机器标识（machine-id）。
//
// 真实交付场景中多台被测机会轮换同一批系统盘，主机名随系统盘镜像重复，
// 因此默认优先采用随机箱/主板固化的 DMI/SMBIOS 标识（系统序列号 → 主板序列号 →
// 系统 UUID → 机箱序列号），并过滤厂商占位符（如 "To be filled by O.E.M."）。
// 都取不到时才回退到主机名，最后回退 "unknown"。
package machineid

import (
	"os"
	"os/exec"
	"strings"
)

// Result 是机器标识解析结果：ID 为最终标识，Source 说明来源（便于审计）。
type Result struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

// 来源常量，写入 flow status --json 等机器可读输出。
const (
	SourceProductSerial    = "sysfs:product_serial"
	SourceBoardSerial      = "sysfs:board_serial"
	SourceProductUUID      = "sysfs:product_uuid"
	SourceChassisSerial    = "sysfs:chassis_serial"
	SourceDMIProductSerial = "dmidecode:system-serial-number"
	SourceDMIBoardSerial   = "dmidecode:baseboard-serial-number"
	SourceDMIUUID          = "dmidecode:system-uuid"
	SourceDMIChassisSerial = "dmidecode:chassis-serial-number"
	SourceHostname         = "hostname"
	SourceUnknown          = "unknown"
	SourceFlag             = "flag:--machine-id"
)

// maxIdentifierLen 防止异常超长输入污染状态文件与路径。
const maxIdentifierLen = 128

// slot 描述一个 DMI 标识字段的 sysfs 路径与 dmidecode 查询项。
type slot struct {
	sysfsPath   string
	dmiField    string
	sysfsSource string
	dmiSource   string
}

// slots 按稳定性排序：机头（系统）序列号 → 主板序列号 → 系统 UUID → 机箱序列号。
// UUID 排在序列号之后，因为部分主板写入的是可重复的默认 UUID。
var slots = []slot{
	{"/sys/class/dmi/id/product_serial", "system-serial-number", SourceProductSerial, SourceDMIProductSerial},
	{"/sys/class/dmi/id/board_serial", "baseboard-serial-number", SourceBoardSerial, SourceDMIBoardSerial},
	{"/sys/class/dmi/id/product_uuid", "system-uuid", SourceProductUUID, SourceDMIUUID},
	{"/sys/class/dmi/id/chassis_serial", "chassis-serial-number", SourceChassisSerial, SourceDMIChassisSerial},
}

// probes 抽象文件读取、外部命令与主机名，便于单元测试注入。
type probes struct {
	readFile func(path string) ([]byte, error)
	run      func(name string, args ...string) ([]byte, error)
	hostname func() (string, error)
}

var defaultProbes = probes{
	readFile: os.ReadFile,
	run:      runDmidecode,
	hostname: os.Hostname,
}

// runDmidecode 执行 dmidecode -s <field>；PATH 缺失时回退常见绝对路径。
func runDmidecode(name string, args ...string) ([]byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		for _, p := range []string{"/usr/sbin/dmidecode", "/sbin/dmidecode", "/usr/bin/dmidecode", "/usr/local/sbin/dmidecode"} {
			if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
				path = p
				break
			}
		}
		if path == "" {
			return nil, err
		}
	}
	return exec.Command(path, args...).Output()
}

// Resolve 返回本机机器标识；显式 --machine-id 由调用方优先处理，不经过本函数。
func Resolve() Result {
	return resolveWith(defaultProbes)
}

// resolveWith 用指定探针解析标识：sysfs 优先，缺失时回退 dmidecode，
// 再回退主机名与 "unknown"。
func resolveWith(p probes) Result {
	for _, s := range slots {
		if data, err := p.readFile(s.sysfsPath); err == nil {
			if v, ok := normalize(string(data)); ok {
				return Result{ID: v, Source: s.sysfsSource}
			}
			// sysfs 可读但为占位符：dmidecode 查询的是同一字段，无需再启动子进程。
			continue
		}
		if out, err := p.run("dmidecode", "-s", s.dmiField); err == nil {
			if v, ok := normalize(string(out)); ok {
				return Result{ID: v, Source: s.dmiSource}
			}
		}
	}
	if h, err := p.hostname(); err == nil {
		if v, ok := normalize(h); ok && !isGenericHostname(v) {
			return Result{ID: v, Source: SourceHostname}
		}
	}
	return Result{ID: "unknown", Source: SourceUnknown}
}

// isGenericHostname 判断主机名是否过于通用、无法唯一标识机器。
func isGenericHostname(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "localhost", "localhost.localdomain", "unknown", "host", "linux":
		return true
	}
	return false
}

// Normalize 规范化候选标识：去空白与首尾引号，过滤占位符/异常值。
// 返回值 ok=false 表示该候选不可用。
func Normalize(raw string) (string, bool) {
	return normalize(raw)
}

// normalize 实现 Normalize 的纯函数逻辑。
func normalize(raw string) (string, bool) {
	v := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\x00"))
	v = strings.TrimSpace(strings.Trim(v, `"`))
	if v == "" || len([]rune(v)) > maxIdentifierLen {
		return "", false
	}
	if !hasMeaningfulChars(v) {
		return "", false
	}
	if isPlaceholder(v) {
		return "", false
	}
	return v, true
}

// hasMeaningfulChars 要求标识至少包含一个字母或数字（排除纯分隔符/空白）。
func hasMeaningfulChars(v string) bool {
	for _, r := range v {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// placeholderKeys 是已知的厂商占位符（小写、压缩空白、去尾部句点后比较）。
var placeholderKeys = map[string]bool{
	"to be filled by o.e.m":                true,
	"to be filled by oem":                  true,
	"o.e.m":                                true,
	"oem":                                  true,
	"not specified":                        true,
	"not applicable":                       true,
	"not available":                        true,
	"not present":                          true,
	"not set":                              true,
	"none":                                 true,
	"n/a":                                  true,
	"na":                                   true,
	"unknown":                              true,
	"default string":                       true,
	"system serial number":                 true,
	"chassis serial number":                true,
	"base board serial number":             true,
	"baseboard serial number":              true,
	"invalid":                              true,
	"uninitialized":                        true,
	"123456789":                            true,
	"12345678":                             true,
	"1234567890":                           true,
	"0123456789":                           true,
	"03000200-0400-0500-0006-000700080009": true,
	"00020003-0004-0005-0006-000700080009": true,
}

// isPlaceholder 判断标识是否为占位符或可预期的重复默认值。
func isPlaceholder(v string) bool {
	key := strings.ToLower(strings.TrimSpace(v))
	// 压缩连续空白。
	key = strings.Join(strings.Fields(key), " ")
	// 去掉尾部句点后再次比较（"To be filled by O.E.M." → "to be filled by o.e.m"）。
	key = strings.TrimRight(key, ".")
	if placeholderKeys[key] {
		return true
	}
	// 去掉所有分隔符后再判断：0000.../FFFF... 等全同字符默认值。
	compact := strings.NewReplacer("-", "", " ", "", "_", "", ":", "").Replace(key)
	if len(compact) >= 6 {
		allSame := true
		for i := 1; i < len(compact); i++ {
			if compact[i] != compact[0] {
				allSame = false
				break
			}
		}
		if allSame && (compact[0] == '0' || compact[0] == 'f' || compact[0] == 'x') {
			return true
		}
	}
	return false
}
