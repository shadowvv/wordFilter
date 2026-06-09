package wordfilter

// buildCodeMap 收集词库中所有不重复的字符，构建紧凑 code 映射
// 返回 ASCII 数组 + 非 ASCII map
func buildCodeMap(words []WordInfo) ([128]int32, map[rune]int32) {
	var ascii [128]int32
	extCodes := make(map[rune]int32)
	next := int32(1) // 0 保留给 root

	for _, w := range words {
		for _, r := range w.Word {
			if r < 128 {
				if ascii[r] == 0 && r != 0 {
					ascii[r] = next
					next++
				}
			} else {
				if _, ok := extCodes[r]; !ok {
					extCodes[r] = next
					next++
				}
			}
		}
	}
	return ascii, extCodes
}

// encodeRune 将 rune 转为 DAT 内部紧凑 code
// 返回 -1 表示该字符不在词库中，应走 fail 回退路径
// 绝不返回 0（0 是 root 保留 code）
func (d *Detector) encodeRune(r rune) int32 {
	if r < 128 {
		code := d.asciiCodes[r]
		if code == 0 && r != 0 {
			return -1
		}
		return code
	}
	code, ok := d.extCodes[r]
	if !ok {
		return -1
	}
	return code
}

// transition DAT 状态转移
// 返回 -1 表示转移失败
func (d *Detector) transition(state int32, code int32) int32 {
	next := d.base[state] + code
	if next < int32(len(d.check)) && d.check[next] == state {
		return next
	}
	return -1
}
