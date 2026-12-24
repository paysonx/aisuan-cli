package gfserver

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

// 支持的压测工具（必须与 internal/cli 的 --plan 计划执行器识别的工具名一致）。
var supportedStressTools = map[string]bool{
	"gpuburn":     true,
	"nvbandwidth": true,
	"dcgm":        true,
	"nccl-test":   true,
	"fieldiag":    true,
}

// builtinPresets 返回三个内置压测档位的定义。
func builtinPresets() []server.StressPreset {
	return []server.StressPreset{
		{
			Name:    "burn-30m",
			Builtin: true,
			Profile: contract.StressProfile{
				Name:  "gpuburn",
				Tools: []contract.StressTool{{Name: "gpuburn", Duration: 1800}},
			},
		},
		{
			Name:    "full-delivery",
			Builtin: true,
			Profile: contract.StressProfile{
				Name: "full-delivery",
				Tools: []contract.StressTool{
					{Name: "gpuburn", Duration: 1800},
					{Name: "nvbandwidth"},
					{Name: "dcgm", Args: []string{"4"}},
					{Name: "nccl-test"},
					{Name: "fieldiag"},
				},
			},
		},
		{
			Name:    "burn-24h",
			Builtin: true,
			Profile: contract.StressProfile{
				Name:  "gpuburn",
				Tools: []contract.StressTool{{Name: "gpuburn", Duration: 86400}},
			},
		},
	}
}

func validPresetName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// normalizeProfile 校验并规范化压测档位内容：工具名必须在白名单内、时长非负、名称非空。
func normalizeProfile(profile *contract.StressProfile, fallbackName string) (contract.StressProfile, error) {
	if profile == nil {
		return contract.StressProfile{}, errors.New("profile 不能为空")
	}
	if len(profile.Tools) == 0 {
		return contract.StressProfile{}, errors.New("profile.tools 不能为空")
	}
	out := contract.StressProfile{
		Name:  strings.TrimSpace(profile.Name),
		Tools: make([]contract.StressTool, 0, len(profile.Tools)),
	}
	if out.Name == "" {
		out.Name = fallbackName
	}
	for i, tool := range profile.Tools {
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			return contract.StressProfile{}, fmt.Errorf("profile.tools[%d].name 不能为空", i)
		}
		if !supportedStressTools[name] {
			return contract.StressProfile{}, fmt.Errorf("不支持的压测工具：%s（仅支持 gpuburn、nvbandwidth、dcgm、nccl-test、fieldiag）", name)
		}
		if tool.Duration < 0 {
			return contract.StressProfile{}, fmt.Errorf("profile.tools[%d].duration 不能为负数", i)
		}
		normalized := contract.StressTool{Name: name, Duration: tool.Duration}
		if len(tool.Args) > 0 {
			args := make([]string, 0, len(tool.Args))
			for _, arg := range tool.Args {
				arg = strings.TrimSpace(arg)
				if arg == "" {
					return contract.StressProfile{}, fmt.Errorf("profile.tools[%d].args 不能包含空参数", i)
				}
				args = append(args, arg)
			}
			normalized.Args = args
		}
		out.Tools = append(out.Tools, normalized)
	}
	return out, nil
}

func profileToolNames(p contract.StressProfile) string {
	names := make([]string, 0, len(p.Tools))
	for _, tool := range p.Tools {
		names = append(names, tool.Name)
	}
	return strings.Join(names, ",")
}

// handleListPresets 处理 GET /api/v1/presets（需登录）。
func (s *Server) handleListPresets(r *ghttp.Request) {
	presets, err := s.store.ListPresets()
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	if presets == nil {
		presets = []server.StressPreset{}
	}
	writeJSON(r, http.StatusOK, map[string]any{"presets": presets})
}

type savePresetRequest struct {
	Name    string                  `json:"name"`
	Profile *contract.StressProfile `json:"profile"`
}

// handleCreatePreset 处理 POST /api/v1/presets（仅 admin/reviewer）。
func (s *Server) handleCreatePreset(r *ghttp.Request) {
	var req savePresetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validPresetName(name) {
		writeErr(r, http.StatusBadRequest, "档位名称仅支持字母、数字、点、下划线与连字符（1-64 位）")
		return
	}
	profile, err := normalizeProfile(req.Profile, name)
	if err != nil {
		writeErr(r, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.GetPreset(name); err == nil {
		writeErr(r, http.StatusBadRequest, "档位已存在："+name)
		return
	} else if !errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	if err := s.store.UpsertPreset(server.StressPreset{Name: name, Profile: profile, Builtin: false}); err != nil {
		s.audit(r, "preset.create", name, "", "工具="+profileToolNames(profile), "failed")
		writeErr(r, http.StatusInternalServerError, "保存压测档位失败："+err.Error())
		return
	}
	preset, err := s.store.GetPreset(name)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	s.audit(r, "preset.create", name, "", "工具="+profileToolNames(profile), "success")
	s.logf("info", "presets", "创建压测档位：%s（工具：%s）", name, profileToolNames(profile))
	writeJSON(r, http.StatusOK, map[string]any{"preset": preset})
}

// handleUpdatePreset 处理 PUT /api/v1/presets/:name（仅 admin/reviewer）。
func (s *Server) handleUpdatePreset(r *ghttp.Request) {
	name := strings.TrimSpace(r.Get("name").String())
	existing, err := s.store.GetPreset(name)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "档位不存在："+name)
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	var req savePresetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	profile, err := normalizeProfile(req.Profile, existing.Name)
	if err != nil {
		writeErr(r, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpsertPreset(server.StressPreset{Name: existing.Name, Profile: profile, Builtin: existing.Builtin}); err != nil {
		s.audit(r, "preset.update", existing.Name, "", "工具="+profileToolNames(profile), "failed")
		writeErr(r, http.StatusInternalServerError, "保存压测档位失败："+err.Error())
		return
	}
	preset, err := s.store.GetPreset(existing.Name)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	detail := "工具=" + profileToolNames(profile)
	if existing.Builtin {
		detail += "（内置档位）"
	}
	s.audit(r, "preset.update", existing.Name, "", detail, "success")
	s.logf("info", "presets", "修改压测档位：%s（工具：%s）", existing.Name, profileToolNames(profile))
	writeJSON(r, http.StatusOK, map[string]any{"preset": preset})
}

// handleDeletePreset 处理 DELETE /api/v1/presets/:name（仅 admin/reviewer；内置档位禁止删除）。
func (s *Server) handleDeletePreset(r *ghttp.Request) {
	name := strings.TrimSpace(r.Get("name").String())
	preset, err := s.store.GetPreset(name)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "档位不存在："+name)
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+err.Error())
		return
	}
	if preset.Builtin {
		writeErr(r, http.StatusBadRequest, "内置档位禁止删除："+name)
		return
	}
	if err := s.store.DeletePreset(name); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "档位不存在："+name)
			return
		}
		s.audit(r, "preset.delete", name, "", "删除压测档位", "failed")
		writeErr(r, http.StatusInternalServerError, "删除压测档位失败："+err.Error())
		return
	}
	s.audit(r, "preset.delete", name, "", "删除压测档位", "success")
	s.logf("info", "presets", "删除压测档位：%s", name)
	writeJSON(r, http.StatusOK, map[string]any{"ok": true})
}
