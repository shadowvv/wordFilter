package wordfilter

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// rawWord JSON 解析用临时结构
type rawWord struct {
	Word     string `json:"word"`
	Category int32  `json:"category"`
	Level    int32  `json:"level"`
}

// validateWord 校验单个敏感词
// 跳过空字符串、过长、非法字符
func validateWord(word string) error {
	if strings.TrimSpace(word) == "" {
		return ErrEmptyWord
	}
	// 单字符词不做过滤（误杀太高），但保留在词库中
	// 如果一定要过滤单字符，去掉这个判断
	// 限制最大长度 50 个字符
	if len([]rune(word)) > 50 {
		return ErrWordTooLong
	}
	return nil
}

// LoadWords 从 JSON 文件加载词库
// 非法词条记录 warn 日志后跳过，不因一条脏数据拒绝整个词库
const cacheFile = "data/words_cache.json"

// persistLocalCache 持久化词库到本地缓存
func persistLocalCache(words []WordInfo, version string) {
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0755); err != nil {
		log.Printf("WARN: failed to create cache dir: %v", err)
		return
	}
	data, err := json.Marshal(map[string]interface{}{
		"version": version,
		"words":   words,
	})
	if err != nil {
		log.Printf("WARN: failed to marshal local cache: %v", err)
		return
	}
	if err := os.WriteFile(cacheFile, data, 0644); err != nil {
		log.Printf("WARN: failed to write local cache: %v", err)
	}
}

// loadFromLocalCache 从本地缓存加载词库
func loadFromLocalCache() ([]WordInfo, error) {
	words, _, err := LoadWords(cacheFile)
	return words, err
}

func LoadWords(path string) ([]WordInfo, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}

	var config struct {
		Version string    `json:"version"`
		Words   []rawWord `json:"words"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, "", err
	}

	var words []WordInfo
	for _, rw := range config.Words {
		if err := validateWord(rw.Word); err != nil {
			log.Printf("WARN: skip invalid word %q: %v", rw.Word, err)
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
