package wordfilter

import (
	"testing"
)

func makeDetector(t *testing.T, words []WordInfo) *Detector {
	t.Helper()
	d, err := BuildDetector(words)
	if err != nil {
		t.Fatalf("BuildDetector failed: %v", err)
	}
	return d
}

func TestEmptyWordList(t *testing.T) {
	d := makeDetector(t, nil)
	if d.HasSensitive("test") {
		t.Error("empty word list should not match")
	}
	if r := d.FindFirst("test"); r != nil {
		t.Error("empty word list should return nil")
	}
	if rs := d.FindAll("test"); len(rs) != 0 {
		t.Error("empty word list should return empty")
	}
	if r := d.Replace("test", '*'); r != "test" {
		t.Errorf("empty word list should not replace: got %q", r)
	}
}

func TestSingleWord(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	if !d.HasSensitive("xabcy") {
		t.Error("should detect abc in xabcy")
	}
	r := d.FindFirst("xabcy")
	if r == nil || r.Word != "abc" || r.Start != 1 || r.End != 4 {
		t.Errorf("FindFirst got %+v", r)
	}
}

func TestMultiWord(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
		{Word: "bc", Category: 2, Level: 2},
	})

	// overlap: abc and bc both exist
	rs := d.FindAll("xabcy")
	if len(rs) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(rs))
	}
	// should find both abc and bc
	found := false
	for _, r := range rs {
		if r.Word == "abc" {
			found = true
		}
	}
	if !found {
		t.Error("should find 'abc'")
	}
}

func TestChineseWord(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "敏感词", Category: 1, Level: 3},
	})

	if !d.HasSensitive("这是一个敏感词测试") {
		t.Error("should detect Chinese sensitive word")
	}
	r := d.FindFirst("这是一个敏感词测试")
	if r == nil || r.Word != "敏感词" {
		t.Errorf("FindFirst got %+v", r)
	}
}

func TestMixedChineseEnglish(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "fuck", Category: 1, Level: 3},
		{Word: "傻逼", Category: 1, Level: 3},
	})

	text := "你真是个傻逼 and fuck you"
	if !d.HasSensitive(text) {
		t.Error("should detect mixed content")
	}
	r := d.FindFirst(text)
	if r == nil {
		t.Fatal("FindFirst returned nil")
	}
	// 第一个命中应该是"傻逼"（出现在前面）
	if r.Word != "傻逼" {
		t.Errorf("first hit should be 傻逼, got %q", r.Word)
	}
}

func TestNoMatch(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	if d.HasSensitive("hello world") {
		t.Error("should not match")
	}
	if r := d.FindFirst("hello world"); r != nil {
		t.Error("FindFirst should return nil")
	}
}

func TestEmptyString(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	if d.HasSensitive("") {
		t.Error("empty string should not match")
	}
	if r := d.FindFirst(""); r != nil {
		t.Error("FindFirst on empty string should return nil")
	}
}

func TestSpecialChars(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "test", Category: 1, Level: 3},
	})

	// Emoji and special chars should not cause panic or false positive
	text := "👋🌍test🎉"
	if !d.HasSensitive(text) {
		t.Error("should detect test in emoji context")
	}
}

func TestReplace(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	result := d.Replace("xabcy", '*')
	if result != "x***y" {
		t.Errorf("Replace got %q, want %q", result, "x***y")
	}
}

func TestReplaceOverlapMerge(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "bcd", Category: 1, Level: 3},
		{Word: "de", Category: 1, Level: 3},
	})

	// "bcd"[1,4) and "de"[3,5) should merge to [1,5)
	result := d.Replace("abcde", '*')
	if result != "a****" {
		t.Errorf("Replace got %q, want %q", result, "a****")
	}
}

func TestEncodeRuneUnknownChar(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	// Characters not in word list should return -1, not 0
	code := d.encodeRune('你')
	if code == 0 {
		t.Error("unknown char should not return 0 (root code)")
	}
	// code should be -1 since '你' is not in the word list
	if code != -1 {
		t.Errorf("unknown char should return -1, got %d", code)
	}
}

func TestReplaceNoMatch(t *testing.T) {
	d := makeDetector(t, []WordInfo{
		{Word: "abc", Category: 1, Level: 3},
	})

	result := d.Replace("hello world", '*')
	if result != "hello world" {
		t.Errorf("no match should not modify text, got %q", result)
	}
}
