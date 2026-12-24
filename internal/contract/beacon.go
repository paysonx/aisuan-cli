package contract

// NodeReport 是被测机主动上报给服务器端的心跳载荷。
// 服务器端绝不主动发现：节点拿到局域网 IP 后由 aisuan 上报模式推送，systemd 托管。
type NodeReport struct {
	MachineID  string           `json:"machine_id"`
	Hostname   string           `json:"hostname"`
	IPs        []string         `json:"ips"`
	OS         string           `json:"os"`
	SentinelAt string           `json:"sentinel_at"` // RFC3339
	Progress   *ProgressSummary `json:"progress,omitempty"`
}
