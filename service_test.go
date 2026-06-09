package wordfilter

import (
	"os"
	"testing"
)

func TestServiceIntegration(t *testing.T) {
	// 写临时词库文件
	tmpFile := t.TempDir() + "/words.json"
	content := `{
		"version": "test_v1",
		"words": [
			{"word": "敏感词", "category": 1, "level": 3},
			{"word": "bad", "category": 1, "level": 2}
		]
	}`
	if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	svc, err := NewSensitiveService(tmpFile)
	if err != nil {
		t.Fatalf("NewSensitiveService failed: %v", err)
	}

	tests := []struct {
		name string
		text string
		want bool
	}{
		{"chinese hit", "这是一个敏感词测试", true},
		{"english hit", "this is bad word", true},
		{"no hit", "hello world", false},
		{"empty", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := svc.HasSensitive(tt.text); got != tt.want {
				t.Errorf("HasSensitive(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}

	// Test Reload
	newWords := []WordInfo{
		{Word: "newswear", Category: 1, Level: 3},
	}
	if err := svc.Reload(newWords, "test_v2"); err != nil {
		t.Fatalf("Reload failed: %v", err)
	}

	if svc.HasSensitive("bad") {
		t.Error("after reload, 'bad' should not be sensitive")
	}
	if !svc.HasSensitive("newswear") {
		t.Error("after reload, 'newswear' should be sensitive")
	}

	// Test Detector direct access
	d := svc.Detector()
	if d == nil {
		t.Fatal("Detector() returned nil")
	}
}

func TestBuilderInvalidChars(t *testing.T) {
	d, err := BuildDetector([]WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})
	if err != nil {
		t.Fatalf("BuildDetector failed: %v", err)
	}

	// Unknown chars reset state, so "ab💀c" should NOT match "abc"
	if d.HasSensitive("ab💀c") {
		t.Error("emoji between chars should break match")
	}

	// But continuous "abc" should still work
	if !d.HasSensitive("💀abc💀") {
		t.Error("emoji before and after should not break match")
	}
}
