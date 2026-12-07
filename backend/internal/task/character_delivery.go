package task

import (
	"encoding/json"
	"strings"

	"infinite-canvas/backend/internal/model"
)

type AssetVisualIdentity struct {
	AssetID         string
	SourceVersionID string
	Operation       string
}

// AssetVisualTarget 只识别明确的资产用途，保留旧三视图任务取回能力。
func AssetVisualTarget(inputJSON string) (AssetVisualIdentity, bool) {
	var input struct {
		Metadata struct {
			AssetID          string `json:"assetId"`
			SourceVersionID  string `json:"sourceAssetVersionId"`
			AssetOperation   string `json:"assetOperation"`
			Operation        string `json:"operation"`
			CharacterAssetID string `json:"characterAssetId"`
			ResolvedVersions []struct {
				AssetID   string `json:"assetId"`
				VersionID string `json:"versionId"`
			} `json:"resolvedCharacterVersions"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(inputJSON), &input) != nil {
		return AssetVisualIdentity{}, false
	}
	meta := input.Metadata
	identity := AssetVisualIdentity{AssetID: strings.TrimSpace(meta.AssetID), SourceVersionID: strings.TrimSpace(meta.SourceVersionID), Operation: meta.AssetOperation}
	if identity.Operation == "" && meta.Operation == "character_turnaround" {
		identity.Operation, identity.AssetID = meta.Operation, strings.TrimSpace(meta.CharacterAssetID)
		for _, version := range meta.ResolvedVersions {
			if version.AssetID == identity.AssetID {
				identity.SourceVersionID = version.VersionID
				break
			}
		}
	}
	switch identity.Operation {
	case "character_turnaround", "scene_image", "prop_image":
		return identity, true
	default:
		return AssetVisualIdentity{}, false
	}
}

func AssetVisualBindingComplete(identity AssetVisualIdentity, representations []model.AssetRepresentation) bool {
	if identity.Operation == "character_turnaround" {
		return CharacterTurnaroundBindingComplete(representations)
	}
	for _, representation := range representations {
		if representation.Role == "primary" && representation.ResourceID != "" && representation.AssetVersionID != "" && representation.MediaType == "image" {
			return true
		}
	}
	return false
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
