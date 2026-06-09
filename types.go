package wordfilter

// WordInfo 敏感词元数据
type WordInfo struct {
	Word     string `json:"word"`
	Category int32  `json:"category"`
	Level    int32  `json:"level"`
}

// MatchResult 命中结果
// Start/End 使用字节偏移，便于 Replace 直接按字节替换
type MatchResult struct {
	Word     string
	Start    int
	End      int
	Category int32
	Level    int32
}

// Detector 核心检测器（DAT 版，只读）
// 构建完成后不再写入，多个 goroutine 可并发读取
type Detector struct {
	base  []int32
	check []int32
	fail  []int32

	// output 连续存储方案
	outputIdx  []int32   // 高 20 位 = 起始偏移，低 12 位 = 长度
	outputData []int32   // 所有状态的 output 平铺

	words      []WordInfo
	asciiCodes [128]int32   // ASCII → compact code，固定数组 O(1)
	extCodes   map[rune]int32 // 非 ASCII → compact code
	root       int32          // 根状态，固定为 0
}

// getOutputs 从连续数组中读取某个状态的所有 output
func (d *Detector) getOutputs(state int32) []int32 {
	packed := d.outputIdx[state]
	offset := packed >> 12
	length := packed & 0xFFF
	return d.outputData[offset : offset+length]
}

// buildResult 根据 wordID 和命中结束字节位置构造 MatchResult
func (d *Detector) buildResult(wordID int32, endByte int) *MatchResult {
	w := d.words[wordID]
	return &MatchResult{
		Word:     w.Word,
		End:      endByte,
		Start:    endByte - len(w.Word),
		Category: w.Category,
		Level:    w.Level,
	}
}
