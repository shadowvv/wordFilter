package wordfilter

import (
	"sort"
	"strings"
)

// FindFirst 命中即返回
// 适用于聊天、昵称等场景
// 返回 nil 表示无命中
func (d *Detector) FindFirst(text string) *MatchResult {
	state := d.root
	bytePos := 0

	for _, r := range text {
		code := d.encodeRune(r)
		runeLen := len(string(r))

		if code == -1 {
			// 未知字符：重置到 root，跳过
			state = d.root
			bytePos += runeLen
			continue
		}

		for state != d.root && d.transition(state, code) == -1 {
			state = d.fail[state]
		}

		next := d.transition(state, code)
		if next != -1 {
			state = next
		}

		if outputs := d.getOutputs(state); len(outputs) > 0 {
			return d.buildResult(outputs[0], bytePos+runeLen)
		}

		bytePos += runeLen
	}

	return nil
}

// HasSensitive 快速检查是否包含敏感词
func (d *Detector) HasSensitive(text string) bool {
	return d.FindFirst(text) != nil
}

// FindAll 查找全部命中
// 适用于审核日志、运营后台、批量检测
func (d *Detector) FindAll(text string) []MatchResult {
	var results []MatchResult
	state := d.root
	bytePos := 0

	for _, r := range text {
		code := d.encodeRune(r)
		runeLen := len(string(r))

		if code == -1 {
			state = d.root
			bytePos += runeLen
			continue
		}

		for state != d.root && d.transition(state, code) == -1 {
			state = d.fail[state]
		}

		next := d.transition(state, code)
		if next != -1 {
			state = next
		}

		for _, wordID := range d.getOutputs(state) {
			results = append(results, *d.buildResult(wordID, bytePos+runeLen))
		}

		bytePos += runeLen
	}

	return results
}

// Replace 替换敏感词
// 策略：贪婪合并重叠区间
// 如 "abcde" 命中 "bcd"[1,4) 和 "de"[3,5) → 合并为 [1,5) → "a****"
func (d *Detector) Replace(text string, repl rune) string {
	matches := d.FindAll(text)
	if len(matches) == 0 {
		return text
	}

	// 收集命中区间（字节偏移）
	type span struct{ start, end int }
	spans := make([]span, 0, len(matches))
	for _, m := range matches {
		spans = append(spans, span{start: m.Start, end: m.End})
	}

	// 贪婪合并重叠/相邻区间
	sort.Slice(spans, func(i, j int) bool {
		return spans[i].start < spans[j].start
	})
	merged := make([]span, 0, len(spans))
	for _, s := range spans {
		if len(merged) > 0 && s.start <= merged[len(merged)-1].end {
			if s.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = s.end
			}
		} else {
			merged = append(merged, s)
		}
	}

	// 将字节偏移转换为 rune 索引
	byteToRune := make([]int, len(text)+1)
	runeCount := 0
	for i := range text {
		byteToRune[i] = runeCount
		runeCount++
	}
	byteToRune[len(text)] = runeCount

	// 用 strings.Builder 构建结果
	var buf strings.Builder
	lastEnd := 0
	for _, s := range merged {
		// 写入未被替换的部分
		buf.WriteString(text[lastEnd:s.start])
		// 替换 span 中的每个 rune
		spanRunes := byteToRune[s.end] - byteToRune[s.start]
		for i := 0; i < spanRunes; i++ {
			buf.WriteRune(repl)
		}
		lastEnd = s.end
	}
	// 写入剩余部分
	buf.WriteString(text[lastEnd:])

	return buf.String()
}
