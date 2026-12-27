package huahua

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"yingce/backend/internal/service"
)

// huahuaSkinJSON 是「花花」皮肤的令牌，与 HC-04 前端 apps/huahua-canvas-ui/src/themes/huahua/skin.ts 一致：
// 只列出与经典黑白不同的令牌，其余沿用上游的经典黑白（与前端 ...classic 的写法相同）。
//
//go:embed huahua_skin.json
var huahuaSkinJSON []byte

// SkinID 是「花花」皮肤 ID（= 前端 HUAHUA_SKIN_ID）。
const SkinID = "huahua"

type huahuaSkinSpec struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Light       map[string]any `json:"light"`
	Dark        map[string]any `json:"dark"`
	Components  map[string]any `json:"components"`
}

// buildHuahuaSkin 以经典黑白为底，叠加花花令牌，得到上游皮肤库里的一条皮肤。
func buildHuahuaSkin(classic service.AppearanceSkinTheme) (service.AppearanceSkinTheme, error) {
	var spec huahuaSkinSpec
	if err := json.Unmarshal(huahuaSkinJSON, &spec); err != nil {
		return service.AppearanceSkinTheme{}, fmt.Errorf("花花皮肤数据无效：%w", err)
	}
	base, err := json.Marshal(classic.Tokens)
	if err != nil {
		return service.AppearanceSkinTheme{}, err
	}
	var tokens map[string]any
	if err := json.Unmarshal(base, &tokens); err != nil {
		return service.AppearanceSkinTheme{}, err
	}
	overlay := func(key string, values map[string]any) {
		section, _ := tokens[key].(map[string]any)
		if section == nil {
			section = map[string]any{}
		}
		for k, v := range values {
			section[k] = v
		}
		tokens[key] = section
	}
	overlay("light", spec.Light)
	overlay("dark", spec.Dark)
	overlay("components", spec.Components)
	merged, err := json.Marshal(tokens)
	if err != nil {
		return service.AppearanceSkinTheme{}, err
	}
	skin := service.AppearanceSkinTheme{ID: spec.ID, Name: spec.Name, Description: spec.Description, Locked: true}
	if err := json.Unmarshal(merged, &skin.Tokens); err != nil {
		return service.AppearanceSkinTheme{}, err
	}
	return skin, nil
}
