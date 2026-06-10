// 压测用大词库生成器
// 生成 10 万条模拟敏感词用于性能测试
package wordfilter

import (
	"math/rand"
	"strings"
)

// generateBenchWords 生成指定数量的模拟敏感词
// 包含中文 + 英文混合，模拟真实词库场景
func generateBenchWords(count int) []WordInfo {
	words := make([]WordInfo, 0, count)

	// 中文词根池
	cnPrefix := []string{"赌", "毒", "骗", "假", "色", "暴", "恐", "黑", "黄", "私"}
	cnSuffix := []string{"博", "品", "子", "钱", "情", "力", "怖", "市", "色", "服"}
	cnMid := []string{"博", "网", "站", "彩", "票", "场", "城", "盘", "局", "码"}

	// 英文词根池
	enWords := []string{"fuck", "shit", "damn", "ass", "bitch", "crap",
		"gamble", "casino", "poker", "slot", "bet", "lottery",
		"drug", "weed", "cocaine", "heroin",
		"hack", "cheat", "crack", "phish", "spam",
		"porn", "xxx", "sex", "nude", "adult"}

	// 生成中文词
	for i := 0; i < count/2; i++ {
		var sb strings.Builder
		length := rand.Intn(4) + 2 // 2-5 个字
		for j := 0; j < length; j++ {
			switch j {
			case 0:
				sb.WriteString(cnPrefix[rand.Intn(len(cnPrefix))])
			case length - 1:
				sb.WriteString(cnSuffix[rand.Intn(len(cnSuffix))])
			default:
				sb.WriteString(cnMid[rand.Intn(len(cnMid))])
			}
		}
		words = append(words, WordInfo{
			Word:     sb.String(),
			Category: int32(rand.Intn(8) + 1),
			Level:    int32(rand.Intn(3) + 1),
		})
	}

	// 生成英文词
	for i := 0; i < count-count/2; i++ {
		base := enWords[rand.Intn(len(enWords))]
		// 部分加前后缀
		suffix := []string{"ing", "er", "ed", ""}
		words = append(words, WordInfo{
			Word:     base + suffix[rand.Intn(len(suffix))],
			Category: int32(rand.Intn(8) + 1),
			Level:    int32(rand.Intn(3) + 1),
		})
	}

	// 去重（保留最后出现的）
	seen := make(map[string]bool)
	dedup := make([]WordInfo, 0, len(words))
	for i := len(words) - 1; i >= 0; i-- {
		w := words[i].Word
		if !seen[w] {
			seen[w] = true
			dedup = append([]WordInfo{words[i]}, dedup...)
		}
	}

	return dedup
}

// benchTextCN 生成中文测试文本
func benchTextCN(length int) string {
	chars := []rune("这是一段正常的聊天测试文本游戏玩家在讨论游戏攻略和活动内容大家都很开心欢迎新玩家加入我们的公会")
	var sb strings.Builder
	for sb.Len() < length {
		sb.WriteRune(chars[rand.Intn(len(chars))])
	}
	return sb.String()
}

// benchTextMixed 生成中英文混合测试文本
func benchTextMixed(length int) string {
	cn := "今天天气真好我们来讨论一下游戏攻略"
	en := "hello world this is a normal chat message"
	var sb strings.Builder
	for sb.Len() < length {
		if rand.Intn(2) == 0 {
			sb.WriteString(cn[rand.Intn(len(cn)):])
		} else {
			sb.WriteString(en[rand.Intn(len(en)):])
		}
	}
	return sb.String()[:length]
}

// benchTextDirty 生成含敏感词的测试文本
func benchTextDirty(length int, words []WordInfo) string {
	base := benchTextMixed(length)
	if len(words) == 0 {
		return base
	}
	// 在随机位置插入敏感词
	pos := rand.Intn(length / 2)
	w := words[rand.Intn(len(words))]
	if pos+len(w.Word) < length {
		return base[:pos] + w.Word + base[pos:]
	}
	return base
}

func init() {
	rand.Seed(42)
}
