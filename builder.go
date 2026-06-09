package wordfilter

import "sort"

// BuildDetector 从词库列表构建完整的 Detector
func BuildDetector(words []WordInfo) (*Detector, error) {
	// 1. 构建 codeMap
	asciiCodes, extCodes := buildCodeMap(words)

	codeMap := func(r rune) int32 {
		if r < 128 {
			return asciiCodes[r]
		}
		return extCodes[r]
	}

	// 2. 构建 Trie
	root := buildTrie(words)

	// 3. 收集节点（分配 id 0,1,2,...）
	nodes := collectNodes(root)

	// 4. BFS 构建 fail 指针
	buildFail(root)

	// 5. 合并 fail 链 output
	mergeFailOutputs(nodes)

	// 6. DAT 压缩
	base, check := buildDAT(root, codeMap)

	// 7. 构建 datPos → node 映射
	maxPos := int32(len(base))
	posToNode := make([]*trieNode, maxPos)
	for _, node := range nodes {
		if node.datPos < maxPos {
			posToNode[node.datPos] = node
		}
	}

	// 8. output 连续数组压缩（按 datPos 索引）
	outputIdx := make([]int32, maxPos)
	outputData := make([]int32, 0)
	for pos := int32(0); pos < maxPos; pos++ {
		if posToNode[pos] == nil {
			continue
		}
		node := posToNode[pos]
		offset := len(outputData)
		outputData = append(outputData, node.outputs...)
		outputIdx[pos] = int32(offset<<12 | len(node.outputs))
	}

	// 9. 填充 fail 数组（按 datPos 索引）
	fail := make([]int32, maxPos)
	for pos := int32(0); pos < maxPos; pos++ {
		if posToNode[pos] == nil || posToNode[pos].fail == nil {
			fail[pos] = 0
			continue
		}
		fail[pos] = posToNode[pos].fail.datPos
	}

	// 10. 构造最终 Detector
	d := &Detector{
		base:       base,
		check:      check,
		fail:       fail,
		outputIdx:  outputIdx,
		outputData: outputData,
		words:      words,
		asciiCodes: asciiCodes,
		extCodes:   extCodes,
		root:       0,
	}

	return d, nil
}

// buildDAT 从 Trie 压缩为 Double Array Trie
// 使用 -1 作为 check 数组的"未使用"标记，避免 root.datPos=0 的冲突
func buildDAT(root *trieNode, codeMap func(rune) int32) ([]int32, []int32) {
	size := estimateNodeCount(root)
	if size < 64 {
		size = 64
	}
	base := make([]int32, size)
	check := make([]int32, size)
	// 初始化 check 为 -1（未使用标记）
	for i := range check {
		check[i] = -1
	}

	// 确保 root 的位置是 0
	root.datPos = 0

	queue := []*trieNode{root}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]

		children := sortedChildren(node.children, codeMap)
		if len(children) == 0 {
			continue
		}

		for x := int32(1); ; x++ {
			ok := true
			for _, child := range children {
				pos := x + child.code
				if pos >= int32(len(check)) {
					newSize := pos + 1000
					newBase := make([]int32, newSize)
					newCheck := make([]int32, newSize)
					copy(newBase, base)
					// 新空间初始化 -1
					for i := len(check); i < int(newSize); i++ {
						newCheck[i] = -1
					}
					copy(newCheck, check)
					base, check = newBase, newCheck
				}
				if check[pos] != -1 {
					ok = false
					break
				}
			}
			if ok {
				base[node.datPos] = x
				for _, child := range children {
					pos := x + child.code
					child.node.datPos = pos
					check[pos] = node.datPos
				}
				break
			}
		}

		for _, child := range children {
			queue = append(queue, child.node)
		}
	}

	return base, check
}

type childEntry struct {
	node *trieNode
	code int32
}

func sortedChildren(children map[rune]*trieNode, codeMap func(rune) int32) []childEntry {
	entries := make([]childEntry, 0, len(children))
	for r, node := range children {
		entries = append(entries, childEntry{node: node, code: codeMap(r)})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].code < entries[j].code
	})
	return entries
}

func estimateNodeCount(root *trieNode) int {
	count := 0
	queue := []*trieNode{root}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		count++
		for _, child := range node.children {
			queue = append(queue, child)
		}
	}
	return count
}
