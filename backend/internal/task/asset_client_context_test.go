package task

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAssetClientContextOnlyReturnsSafeIdentity(t *testing.T) {
	context := ClientContextFromInput(`{"config":{"apiKey":"private-key"},"prompt":"private-prompt","metadata":{"domainProjectId":"project","assetId":"asset","sourceAssetVersionId":"version","assetOperation":"scene_image","assetGenerationBatchId":"batch","assetGenerationItemId":"item","otherSecret":"hidden"}}`)
	if context == nil || context.AssetID != "asset" || context.SourceAssetVersionID != "version" || context.AssetOperation != "scene_image" || context.AssetGenerationBatchID != "batch" || context.AssetGenerationItemID != "item" {
		t.Fatalf("资产任务关联不完整：%+v", context)
	}
	encoded, err := json.Marshal(context)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-key", "private-prompt", "hidden"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("安全回执泄露了生成正文或凭据")
		}
	}
	if context := ClientContextFromInput(`{"metadata":{"domainProjectId":"project","assetId":"asset","sourceAssetVersionId":"version","assetOperation":"unknown"}}`); context != nil {
		t.Fatal("未知用途被识别为资产生成任务")
	}
}
