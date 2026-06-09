# 敏感词过滤系统设计文档（最终版）

## 0. 修订记录

| 版本 | 日期 | 说明 |
|------|------|------|
| v2.1 | 2025-06-09 | Senior Engineer 评审修复：output 改用连续数组 + offset、encodeRune 未知字符返回 -1、DAT 压缩策略细化、字节偏移明确、Replace 重叠策略定义、内存估算修正 |
| v2.0 | 2025-06-09 | 架构评审后优化：明确编码方案、修复 fail 链 output 问题、补充容错/降级/日志细节 |

---

## 1. 设计目标

本系统用于游戏服务器中的敏感词检测，适用于以下场景：

- 世界聊天
- 联盟聊天
- 私聊
- 昵称检测
- 邮件内容检测
- 联盟公告检测
- 玩家签名检测

核心目标：

| 要求 | 指标 |
|------|------|
| 查询性能 | `O(n)`，n = 文本长度，不受词库大小影响 |
| 词库规模 | 支持 5 万 ~ 50 万敏感词 |
| 并发安全 | 查询路径无锁 |
| 热更新 | 不重启服务器热加载词库 |
| 分类支持 | 按类别和风险等级处理命中结果 |
| 查询模式 | 命中即返回（`HasSensitive`）和查找全部命中（`FindAll`） |
| GC 压力 | 尽量低，查询路径零分配 |

实现方案：

```
AC 自动机 + Double Array Trie + atomic.Value 热切换 + JSON 词库配置
```

---

## 2. 整体架构

```text
                    ┌────────────────────────┐
                    │  敏感词 JSON 配置文件    │
                    │  words.json / remote    │
                    └───────────┬────────────┘
                                │
                                v
                    ┌──────────────────────┐
                    │  DictBuilder          │
                    │  ═════════════════    │
                    │  1. 解析 JSON → []WordInfo  │
                    │  2. 校验 & 去重 & 排序      │
                    │  3. 构建 Trie 树            │
                    │  4. BFS 构建 fail 指针       │
                    │  5. 合并 fail 链 output      │
                    │  6. 压缩为 DAT 数组          │
                    │  7. 输出 Detector（只读）    │
                    └───────────┬────────────┘
                                │
                                v
                    ┌──────────────────────┐
                    │  Detector（只读）     │
                    │  base / check / fail  │
                    │  output（连续数组）   │
                    │  words                │
                    └───────────┬────────────┘
                                │
                    ┌───────────┴────────────┐
                    │  SensitiveService       │
                    │  atomic.Value 持有      │
                    │  HasSensitive / FindFirst│
                    │  FindAll / Replace      │
                    │  Reload（热更新入口）    │
                    └──────┬────────┬─────────┘
                           │        │
              ┌────────────┘        └────────────┐
              v                                   v
         ChatCheck / NameCheck              MailCheck / 审核日志
```

---

## 3. 词库配置格式（JSON）

### 3.1 配置文件结构

```json
{
  "version": "20250609_v1",
  "words": [
    { "word": "傻逼", "category": 1, "level": 3 },
    { "word": "代练", "category": 2, "level": 2 },
    { "word": "fuck", "category": 1, "level": 2 },
    { "word": "免费领取", "category": 2, "level": 1 }
  ]
}
```

### 3.2 分类和等级

```text
category:
  1: 辱骂     2: 广告     3: 外挂     4: 色情
  5: 政治     6: 诈骗     7: 联系方式   8: 竞品

level:
  1: 低风险    记录日志
  2: 中风险    替换或提交审核
  3: 高风险    直接拒绝
```

### 3.3 加载方式

支持两种加载源：

```text
本地文件：words.json（服务器启动时加载）
远程拉取：运营后台推送 → 生成 JSON → HTTP 接口拉取

两者互斥，远程拉取失败时回退到本地文件。
```

### 3.4 容错加载逻辑

```go
func LoadWords(path string) ([]WordInfo, string, error) {
    data, err := os.ReadFile(path)
    if err != nil {
        return nil, "", err
    }

    var config struct {
        Version string     `json:"version"`
        Words   []rawWord  `json:"words"`
    }
    if err := json.Unmarshal(data, &config); err != nil {
        return nil, "", err
    }

    var words []WordInfo
    for _, rw := range config.Words {
        // 跳过空字符串、过长的词、非法字符
        if err := validateWord(rw.Word); err != nil {
            log.Warn("skip invalid word", zap.String("word", rw.Word), zap.Error(err))
            continue
        }
        words = append(words, WordInfo{
            Word:     rw.Word,
            Category: rw.Category,
            Level:    rw.Level,
        })
    }

    return words, config.Version, nil
}
```

核心原则：**不因一条脏数据拒绝整个词库**，非法词条记录 warn 日志后跳过。

---

## 4. 数据结构定义

### 4.1 敏感词元数据

```go
type WordInfo struct {
    Word     string `json:"word"`
    Category int32  `json:"category"` // 类别 ID
    Level    int32  `json:"level"`    // 风险等级 1-3
}
```

### 4.2 命中结果

```go
type MatchResult struct {
    Word     string // 命中的敏感词原文
    Start    int    // 命中起始字节偏移
    End      int    // 命中结束字节偏移（不包含）
    Category int32
    Level    int32
}
```

⚠️ `Start` / `End` 统一使用 **字节偏移**（不是 rune 索引），便于 `Replace` 直接按字节截取替换。

### 4.3 核心检测器（DAT 版）

```go
type Detector struct {
    base  []int32    // DAT base 数组
    check []int32    // DAT check 数组
    fail  []int32    // AC 失败指针

    // output 连续存储方案：所有状态的 output 平铺到一个连续数组，
    // 用 outputIdx 记录每个状态的起始偏移和长度。
    outputIdx  []int32   // 高 20 位 = 起始偏移，低 12 位 = 长度
    outputData []int32   // 所有状态的 output 平铺

    words     []WordInfo    // 敏感词元数据
    asciiCodes [128]int32    // ASCII 字符（0-127）→ code 映射，固定数组 O(1)
    extCodes   map[rune]int32 // 非 ASCII 字符 → code 映射
    root      int32         // 根状态（固定为 0）
}
```

### 4.4 对外服务

```go
type SensitiveService struct {
    detector atomic.Value // *Detector
}
```

---

## 5. 字符编码方案

### 5.1 问题

DAT 的状态转移是 `base[state] + code → next_state`，rune（int32，范围 0x0000~0x10FFFF）直接作为 code 会导致 `base` 数组极度稀疏，浪费内存。

### 5.2 解决方案：紧凑编码

构建阶段，收集词库中所有出现的 **不重复 rune**，建立 rune → compact code 的映射：

```go
func buildCodeMap(words []WordInfo) ([]int32, map[rune]int32) {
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
```

这样每个不重复的 rune 对应一个紧凑的 `int32` code（从 1 开始递增）。

### 5.3 分桶存储

| 范围 | 存储方式 | 查询性能 |
|------|---------|---------|
| ASCII (0-127) | `[128]int32` 固定数组 | O(1)，无分支预测失败 |
| 非 ASCII | `map[rune]int32` | O(1) 均摊，一个 map 查询 |

### 5.4 运行时编码

```go
// encodeRune 将 rune 转为 DAT 内部紧凑 code
// 返回 -1 表示该字符不在词库中（视为无法转移，走 fail 回退路径）
// 注意：绝不返回 0，因为 0 是 root 的保留 code，误用会导致误命中
func (d *Detector) encodeRune(r rune) int32 {
    if r < 128 {
        code := d.asciiCodes[r]
        if code == 0 && r != 0 {
            return -1 // ASCII 字符不在词库中
        }
        return code
    }
    code, ok := d.extCodes[r]
    if !ok {
        return -1 // 未知字符
    }
    return code
}
```

⚠️ **重要**：返回 -1 时调用方走 fail 回退路径，不能尝试转移，防止 code=0 误命中 root 状态。

---

## 6. Double Array Trie 构建流程

### 6.1 状态表示

```
状态使用 int32 索引：
  root = 0
  其他状态从 1 开始递增
```

### 6.2 DAT 状态转移

```go
// 从 state 读取 rune r，转移到下一个状态
// 返回 -1 表示转移失败
func (d *Detector) transition(state int32, code int32) int32 {
    next := d.base[state] + code
    if next < int32(len(d.check)) && d.check[next] == state {
        return next
    }
    return -1
}
```

### 6.3 构建步骤

```text
步骤一：将 []WordInfo 去重、排序、构建普通 Trie（Node 结构）
步骤二：BFS 构建 fail 指针
步骤三：合并 fail 链上的 output
步骤四：将 Trie 压缩为 DAT 数组
步骤五：构建 codeMap
步骤六：输出只读 Detector
```

### 6.4 构建时的临时结构

```go
type trieNode struct {
    children map[rune]*trieNode // 子节点
    fail     *trieNode          // 失败指针
    outputs  []int32            // 命中的词 ID（构建时填充，后续合并到连续数组）
    index    int32              // DAT 数组中的状态索引
    depth    int32              // 节点深度
}
```

DAT 构建完成后，`trieNode` 全部释放，GC 回收。

### 6.5 DAT 压缩算法（从 Trie → 数组）

核心思想：为 Trie 的每个状态分配一个 `base` 值，使得它的所有子节点能无冲突地放进数组。

#### 实现策略（先简单，再优化）

**阶段一：逐位置试探法（先实现，跑通正确性）**

```go
func buildDAT(root *trieNode) ([]int32, []int32) {
    // 1. 估算节点数，预分配 base/check 数组
    size := estimateNodeCount(root) * 2
    base := make([]int32, size)
    check := make([]int32, size)

    // 2. BFS 遍历每个节点
    queue := []*trieNode{root}
    for len(queue) > 0 {
        node := queue[0]
        queue = queue[1:]

        children := sortedCodes(node.children)
        if len(children) == 0 {
            continue
        }

        // 3. 从 1 开始递增试探可用 base
        for x := int32(1); ; x++ {
            ok := true
            for _, code := range children {
                pos := x + code
                if pos >= int32(len(check)) {
                    // 动态扩容
                    newSize := pos + 1000
                    base = append(base, make([]int32, newSize-len(base))...)
                    check = append(check, make([]int32, newSize-len(check))...)
                }
                if check[pos] != 0 {
                    ok = false
                    break
                }
            }
            if ok {
                base[node.index] = x
                for _, code := range children {
                    pos := x + code
                    child := node.children[decodeCode(code)]
                    child.index = pos
                    check[pos] = node.index
                }
                break
            }
        }

        for _, child := range node.children {
            queue = append(queue, child)
        }
    }

    return base, check
}
```

**阶段二：排序 + 空隙检测（压测发现瓶颈后再优化）**

```text
优化思路：
1. 将子节点的 code 排序
2. 计算相邻 code 的间隙（gap）
3. 在 check 数组中寻找连续的空隙段
4. 一次性为当前节点所有子节点分配位置
5. 对扇出大的节点收益明显
```

**性能说明**：
- 阶段一：词库 50 万时，DAT 压缩预计 100~500ms，可接受
- 阶段二：进一步优化到约 50~100ms，非必须
- 构建是离线操作（仅加载/热更新时执行），不影响线上查询

### 6.6 output 连续数组压缩

构建完成后，将各状态的 output 合并到连续数组：

```go
func compactOutputs(nodes []*trieNode) ([]int32, []int32) {
    // 1. 先遍历所有节点，计算总 output 条数
    totalOutputs := 0
    for _, node := range nodes {
        totalOutputs += len(node.outputs)
    }

    // 2. 分配连续数组
    data := make([]int32, 0, totalOutputs)
    idx := make([]int32, len(nodes))

    // 3. 逐状态写入
    for i, node := range nodes {
        offset := len(data)
        data = append(data, node.outputs...)
        // 高 20 位 = offset，低 12 位 = length
        idx[i] = int32(offset<<12 | len(node.outputs))
    }

    return idx, data
}
```

读取时：

```go
func (d *Detector) getOutputs(state int32) []int32 {
    packed := d.outputIdx[state]
    offset := packed >> 12
    length := packed & 0xFFF
    return d.outputData[offset : offset+length]
}
```

这样避免了 150 万个独立的 slice header（每个 24B），将 output 内存降至约 30~40MB。

---

## 7. 查询流程

### 7.1 命中即返回（HasSensitive / FindFirst）

适用于聊天、昵称等场景。

```go
func (d *Detector) FindFirst(text string) *MatchResult {
    state := d.root // 0
    bytePos := 0    // 字节偏移，用于 buildResult

    for _, r := range text {
        code := d.encodeRune(r)

        // fail 链回退（code == -1 时跳过当前字符，留在当前状态继续）
        if code != -1 {
            for state != d.root && d.transition(state, code) == -1 {
                state = d.fail[state]
            }

            next := d.transition(state, code)
            if next != -1 {
                state = next
            }
        }

        // 检查当前状态的 output（已包含 fail 链合并结果）
        outputs := d.getOutputs(state)
        if len(outputs) > 0 {
            wordID := outputs[0]
            return d.buildResult(wordID, bytePos)
        }

        bytePos += len(string(r))
    }

    return nil
}
```

⚠️ **关于字节位置**：
- `MatchResult.Start` / `End` 返回 **字节偏移**（不是 rune 索引）
- 使用独立的 `bytePos` 累加器，每个 rune 遍历后加上 `len(string(r))`
- 便于 `Replace` 直接按字节截取替换

### 7.2 查找全部命中（FindAll）

适用于审核日志、运营后台、批量检测。

```go
func (d *Detector) FindAll(text string) []MatchResult {
    var results []MatchResult
    state := d.root
    bytePos := 0

    for _, r := range text {
        code := d.encodeRune(r)

        if code != -1 {
            for state != d.root && d.transition(state, code) == -1 {
                state = d.fail[state]
            }

            next := d.transition(state, code)
            if next != -1 {
                state = next
            }
        }

        for _, wordID := range d.getOutputs(state) {
            results = append(results, d.buildResult(wordID, bytePos))
        }

        bytePos += len(string(r))
    }

    return results
}
```

### 7.3 替换敏感词（Replace）

```go
func (d *Detector) Replace(text string, repl rune) string {
    // 1. 获取所有命中
    matches := d.FindAll(text)

    // 2. 收集命中区间 [start, end)
    type span struct{ start, end int }
    spans := make([]span, 0, len(matches))
    for _, m := range matches {
        spans = append(spans, span{start: m.Start, end: m.End})
    }

    // 3. 贪婪合并重叠/相邻区间
    //    - "abcde" 命中 "bcd" [1,4) 和 "de" [3,5)
    //    - 合并为 [1,5)，结果 = "a" + "****" = "a****"
    sort.Slice(spans, func(i, j int) bool {
        return spans[i].start < spans[j].start
    })
    merged := make([]span, 0, len(spans))
    for _, s := range spans {
        if len(merged) > 0 && s.start <= merged[len(merged)-1].end {
            // 重叠或相邻 → 合并
            if s.end > merged[len(merged)-1].end {
                merged[len(merged)-1].end = s.end
            }
        } else {
            merged = append(merged, s)
        }
    }

    // 4. 从右向左替换（避免偏移错乱）
    runes := []rune(text)
    for i := len(merged) - 1; i >= 0; i-- {
        s := merged[i]
        prefix := string(runes[:s.start])
        suffix := string(runes[s.end:])
        runes = []rune(prefix + string(repl) + suffix)
    }

    return string(runes)
}
```

### 7.4 关键说明：fail 链 output 合并

**构建阶段**，BFS 构建 fail 指针后，需要**显式合并** fail 链上的 output：

```go
func mergeOutputs(node *trieNode) {
    for node != nil && node.fail != nil {
        node.outputs = append(node.outputs, node.fail.outputs...)
        // 排序去重
        sort.Slice(node.outputs, func(i, j int) bool {
            return node.outputs[i] < node.outputs[j]
        })
        node.outputs = unique(node.outputs)
        node = node.fail
    }
}
```

这样查询时**只需检查当前状态的 output**，不需要在热路径上遍历 fail 链。空间换时间的优化。

---

## 8. 热更新设计

### 8.1 原子替换

```go
func (s *SensitiveService) Reload(words []WordInfo, version string) error {
    start := time.Now()

    detector, err := BuildDetector(words)
    if err != nil {
        log.Error("build detector failed",
            zap.String("version", version),
            zap.Duration("cost", time.Since(start)),
            zap.Error(err),
        )
        return err
    }

    s.detector.Store(detector)

    log.Info("sensitive detector reload success",
        zap.String("version", version),
        zap.Int("word_count", len(words)),
        zap.Int("node_count", len(detector.base)),
        zap.Duration("build_cost", time.Since(start)),
    )
    return nil
}
```

### 8.2 查询路径（无锁）

```go
func (s *SensitiveService) HasSensitive(text string) bool {
    detector := s.detector.Load().(*Detector)
    return detector.FindFirst(text) != nil
}
```

### 8.3 热更新调度

```go
// 方式一：定时拉取（推荐 5 分钟）
go func() {
    ticker := time.NewTicker(5 * time.Minute)
    for range ticker.C {
        words, version, err := fetchRemoteWordList()
        if err != nil {
            log.Warn("fetch remote word list failed", zap.Error(err))
            continue // 不回退，继续使用旧版本
        }
        if version == currentVersion {
            continue
        }
        s.Reload(words, version)
    }
}()

// 方式二：管理后台手动触发
http.HandleFunc("/api/sensitive/reload", func(w http.ResponseWriter, r *http.Request) {
    // ...
})
```

---

## 9. 容错与降级

### 9.1 构建失败

```
保留旧 Detector
打印错误日志 + 告警通知
不影响线上查询
```

### 9.2 服务器启动

```go
func NewSensitiveService(localPath string) (*SensitiveService, error) {
    words, version, err := LoadWords(localPath)
    if err != nil {
        // 尝试加载本地缓存
        cachedWords, err := loadFromLocalCache()
        if err != nil {
            return nil, fmt.Errorf("no valid word list available, start failed")
        }
        words = cachedWords
        version = "cache_fallback"
    }

    detector, err := BuildDetector(words)
    if err != nil {
        return nil, fmt.Errorf("build detector failed: %w", err)
    }

    svc := &SensitiveService{}
    svc.detector.Store(detector)
    return svc, nil
}
```

### 9.3 本地缓存持久化

```go
const cacheFile = "data/words_cache.json"

func persistLocalCache(words []WordInfo, version string) {
    data, _ := json.Marshal(map[string]interface{}{
        "version": version,
        "words":   words,
    })
    os.WriteFile(cacheFile, data, 0644)
}

func loadFromLocalCache() ([]WordInfo, error) {
    return LoadWords(cacheFile)
}
```

---

## 10. 内存与性能分析

### 10.1 内存估算

| 项目 | 50 万词条（平均 3 字） | 说明 |
|------|----------------------|------|
| `base` | 150 万 × 4B = **6MB** | int32 |
| `check` | 150 万 × 4B = **6MB** | int32 |
| `fail` | 150 万 × 4B = **6MB** | int32 |
| `outputIdx` | 150 万 × 4B = **6MB** | 连续数组 + offset |
| `outputData` | 150 万 × 4B = **6MB** | 约每个状态平均 1 个命中 |
| `words` | 50 万 × ~24B ≈ **12MB** | 字符串共享底层 |
| `extCodes` | ~5k 个 rune ≈ **0.5MB** | map 开销 |
| **总计** | **约 42MB** | 如采用 `[][]int32` 约为 80MB |

### 10.2 查询性能

```text
每次查询的分配：
  FindFirst / HasSensitive:    0 次堆分配
  FindAll:                     每次命中 1 次 append

每次查询的步骤（每字符）：
  1 × encodeRune（ASCII: 数组，CJK: map）
  均摊 1~2 次 fail 回退
  1 × getOutputs（切片取子 slice，零拷贝）

场景：100 字中文聊天消息，词库 50 万，预计耗时 < 1μs
```

### 10.3 构建性能

```text
词库 50 万词条构建耗时：
  Trie 构建:      < 50ms
  fail 指针 BFS:  < 30ms
  output 合并:    < 20ms
  DAT 压缩:       100~500ms（逐位置试探法）
  output 压缩:    < 10ms
  总计:           < 600ms

构建期间旧 Detector 正常提供服务，不受影响。
```

---

## 11. 日志规范

### 11.1 系统日志

```go
// 加载成功
log.Info("sensitive detector reload success",
    zap.String("version", version),
    zap.Int("word_count", len(words)),
    zap.Int("node_count", len(detector.base)),
    zap.Duration("build_cost", cost),
)

// 加载失败
log.Error("sensitive detector reload failed",
    zap.String("version", version),
    zap.Duration("cost", time.Since(start)),
    zap.Error(err),
)

// 跳过非法词条
log.Warn("skip invalid word in word list",
    zap.String("word", word),
    zap.Error(err),
)
```

### 11.2 命中日志

**原则**：不记录原文，只记录脱敏信息。

```go
// 聊天命中
log.Warn("chat sensitive hit",
    zap.Int64("user_id", userID),
    zap.String("scene", "world_chat"),
    zap.String("matched_word", result.Word),
    zap.Int32("category", result.Category),
    zap.Int32("level", result.Level),
    // 不记录 chatMsg 原文
)

// Debug 模式下可开启原文记录
if debugMode {
    log.Debug("chat sensitive hit (debug)",
        zap.String("original_text", text),
    )
}
```

---

## 12. 业务接入示例

### 12.1 聊天检测

```go
func CheckChat(userID int64, text string) error {
    detector := sensitiveService.detector.Load().(*Detector)
    result := detector.FindFirst(text)
    if result == nil {
        return nil
    }

    switch result.Level {
    case 3: // 高风险 → 直接拒绝
        return ErrSensitiveWord
    case 2: // 中风险 → 替换后发送或提交审核
        return ErrNeedReview
    case 1: // 低风险 → 仅记录
        logHit(userID, "chat", result)
        return nil
    }
    return nil
}
```

### 12.2 昵称检测

```go
func CheckName(name string) error {
    detector := sensitiveService.detector.Load().(*Detector)
    if detector.FindFirst(name) != nil {
        return ErrInvalidName
    }
    // 额外检查：长度、特殊符号、emoji
    return nil
}
```

### 12.3 邮件批量检测

```go
func CheckMailContent(content string) []MatchResult {
    detector := sensitiveService.detector.Load().(*Detector)
    return detector.FindAll(content)
}
```

---

## 13. 工程化要点

### 13.1 测试策略

```text
单元测试：
  1. 空词库查询不报错
  2. 单字命中
  3. 多字命中
  4. 重叠命中（"ab"和"bc"命中"xabc"）
  5. 中文命中
  6. 混合中英文命中
  7. 无命中
  8. 空字符串
  9. 特殊字符（emoji、标点）
  10. encodeRune 未知字符安全处理
  11. Replace 重叠区间合并正确性

压力测试：
  1. 50 万词库压测 100 字节消息
  2. 并发 1000 goroutine 同时查询
  3. 热更新过程中持续查询
  4. 内存分配零值确认（-benchmem）
```

### 13.2 代码组织

```text
wordFilter/
├── DESIGN.md           ← 设计文档
├── words.json          ← 默认词库配置文件
├── types.go            ← WordInfo / MatchResult 定义
├── encoder.go          ← 字符编码方案（codeMap 构建 + encodeRune）
├── trie.go             ← Trie 构建（临时 trieNode 结构）
├── detector.go         ← Detector 数据结构 + 查询方法
├── builder.go          ← DictBuilder（Trie → DAT 压缩 + output 压缩）
├── service.go          ← SensitiveService（对外接口 + 热更新 + 定时调度）
├── loader.go           ← LoadWords（JSON 解析 + 校验 + 缓存）
├── detector_test.go    ← 单元测试
└── benchmark_test.go   ← 性能测试
```

---

## 14. 总结

| 维度 | 评价 |
|------|------|
| 查询性能 | `O(n)`，无锁，零分配（FindFirst），适合高并发 |
| 内存效率 | 连续数组存储 + output 压缩，GC 友好，50 万词条约 42MB |
| 热更新 | atomic.Value 原子替换，构建失败不影响线上 |
| 配置管理 | JSON 文件，支持本地 + 远程拉取 + 本地缓存降级 |
| 扩展性 | 词库分类 + 风险等级，不同业务可定制处理策略 |
| 实施复杂度 | 中等，DAT 压缩是核心难点，分两阶段实施 |
