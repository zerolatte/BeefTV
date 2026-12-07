package credits

import "testing"

func TestAssetSingleImageUnitsDoNotMultiplyByQuality(t *testing.T) {
	for _, quality := range []string{"low", "high", "4k"} {
		units, err := unitsFor("image", map[string]any{"count": "1", "quality": quality, "size": "4096x4096"})
		if err != nil || units != 1 {
			t.Fatalf("画质通过价格档位表达，图片单位必须为一: %s %d %v", quality, units, err)
		}
	}
}
