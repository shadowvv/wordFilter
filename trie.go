package wordfilter

import "sort"

// trieNode 构建时的临时 Trie 节点
// DAT 构建完成后全部 GC 回收
type trieNode struct {
	children map[rune]*trieNode
	fail     *trieNode
	outputs  []int32   // 命中的词 ID
	id       int32     // 节点编号（collectNodes 分配，0,1,2,...）
	datPos   int32     // DAT 数组中的位置（buildDAT 分配）
	depth    int32
}

// buildTrie 将词库构建为普通 Trie（去重）
func buildTrie(words []WordInfo) *trieNode {
	root := &trieNode{
		children: make(map[rune]*trieNode),
	}

	for id, w := range words {
		node := root
		for _, r := range w.Word {
			child, ok := node.children[r]
			if !ok {
				child = &trieNode{
					children: make(map[rune]*trieNode),
					// 不预设 fail，由 buildFail 统一设置
				}
				node.children[r] = child
			}
			node = child
		}
		// 同一个词可能有多条配置（category/level 不同），去重
		found := false
		for _, oid := range node.outputs {
			if oid == int32(id) {
				found = true
				break
			}
		}
		if !found {
			node.outputs = append(node.outputs, int32(id))
		}
	}

	return root
}

// collectNodes BFS 收集所有节点并分配索引
func collectNodes(root *trieNode) []*trieNode {
	var nodes []*trieNode
	queue := []*trieNode{root}
	nextID := int32(0)

	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]

		node.id = nextID
		node.datPos = nextID // 初始等于 id，buildDAT 会覆盖
		nextID++
		nodes = append(nodes, node)

		for _, child := range node.children {
			child.depth = node.depth + 1
			queue = append(queue, child)
		}
	}
	return nodes
}

// buildFail BFS 构建 fail 指针
func buildFail(root *trieNode) {
	queue := make([]*trieNode, 0, 1024)

	// 第一层子节点的 fail 指向 root
	for _, child := range root.children {
		child.fail = root
		queue = append(queue, child)
	}

	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]

		for r, child := range parent.children {
			// 沿着 parent.fail 链找 child.fail
			fail := parent.fail
			for fail != root {
				if next, ok := fail.children[r]; ok {
					child.fail = next
					break
				}
				fail = fail.fail
			}
			if child.fail == nil || child.fail == parent {
				// 在 root 的子节点中找
				if next, ok := root.children[r]; ok && next != child {
					child.fail = next
				} else {
					child.fail = root
				}
			}
			queue = append(queue, child)
		}
	}
}

// mergeFailOutputs 沿 fail 链合并 output（迭代直到稳定）
// 确保每个节点包含所有可达的命中结果（空间换时间）
func mergeFailOutputs(nodes []*trieNode) {
	// fail 指针是树形结构，需要多次迭代确保上游的 fallback 合并下来
	// 按 depth 排序确保浅层先处理
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].depth < nodes[j].depth
	})

	for _, node := range nodes {
		if node.fail == nil || node.fail == node {
			continue
		}
		if len(node.fail.outputs) == 0 {
			continue
		}
		node.outputs = append(node.outputs, node.fail.outputs...)
		if len(node.outputs) > 1 {
			sort.Slice(node.outputs, func(i, j int) bool {
				return node.outputs[i] < node.outputs[j]
			})
			unique := node.outputs[:1]
			for i := 1; i < len(node.outputs); i++ {
				if node.outputs[i] != node.outputs[i-1] {
					unique = append(unique, node.outputs[i])
				}
			}
			node.outputs = unique
		}
	}
}

// sortedCodes 返回子节点 code 的排序列表
// 用于 DAT 构建时的基础值搜索
func sortedCodes(children map[rune]*trieNode, codeMap func(rune) int32) []int32 {
	codes := make([]int32, 0, len(children))
	for r := range children {
		codes = append(codes, codeMap(r))
	}
	sort.Slice(codes, func(i, j int) bool {
		return codes[i] < codes[j]
	})
	return codes
}
