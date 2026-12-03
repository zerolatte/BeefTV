package task

import (
	"encoding/json"
	"strings"

	"infinite-canvas/backend/internal/model"
)

// CharacterTurnaroundAssetID 仅识别任务冻结的角色操作，不读取提示词猜测用途。
func CharacterTurnaroundAssetID(inputJSON string) (string, bool) {
	var input struct {
		Metadata struct {
			Operation string `json:"operation"`
			AssetID   string `json:"characterAssetId"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(inputJSON), &input) != nil || input.Metadata.Operation != "character_turnaround" {
		return "", false
	}
	return strings.TrimSpace(input.Metadata.AssetID), true
}

// 三视图和主视图必须属于同一角色版本；普通生成产物的 output 表现不算角色绑定。
func CharacterTurnaroundBindingComplete(representations []model.AssetRepresentation) bool {
	roles := make(map[string]map[string]bool)
	for _, representation := range representations {
		if representation.ResourceID == "" || representation.AssetVersionID == "" || (representation.Role != "primary" && representation.Role != "turnaround_sheet") {
			continue
		}
		if roles[representation.AssetVersionID] == nil {
			roles[representation.AssetVersionID] = make(map[string]bool)
		}
		roles[representation.AssetVersionID][representation.Role] = true
	}
	for _, versionRoles := range roles {
		if versionRoles["primary"] && versionRoles["turnaround_sheet"] {
			return true
		}
	}
	return false
}
