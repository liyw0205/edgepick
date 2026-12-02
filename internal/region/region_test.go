package region

import "testing"

func TestChineseDataCenterNames(t *testing.T) {
	for colo, want := range map[string]string{"HKG": "中国香港", " nrt ": "日本东京", "SIN": "新加坡", "SJC": "美国圣何塞", "TPE": "中国台湾台北", "": "未知地区", "ZZZ": "未知地区"} {
		if got := Name(colo); got != want {
			t.Errorf("Name(%q) = %q, want %q", colo, got, want)
		}
	}
}
