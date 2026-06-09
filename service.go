package wordfilter

import (
	"log"
	"sync/atomic"
	"time"
)

// SensitiveService 对业务层暴露的敏感词检测服务
type SensitiveService struct {
	detector atomic.Value // *Detector
	version  atomic.Value // string
}

// NewSensitiveService 创建敏感词检测服务
// 从本地 JSON 文件加载词库，启动失败时尝试加载缓存
func NewSensitiveService(localPath string) (*SensitiveService, error) {
	svc := &SensitiveService{}

	words, version, err := LoadWords(localPath)
	if err != nil {
		// 尝试加载本地缓存
		cachedWords, cacheErr := loadFromLocalCache()
		if cacheErr != nil {
			return nil, err
		}
		words = cachedWords
		version = "cache_fallback"
	}

	detector, err := BuildDetector(words)
	if err != nil {
		return nil, err
	}

	svc.detector.Store(detector)
	svc.version.Store(version)

	log.Printf("INFO: sensitive service initialized, version=%s, words=%d",
		version, len(words))

	return svc, nil
}

// HasSensitive 检查文本是否包含敏感词
func (s *SensitiveService) HasSensitive(text string) bool {
	d := s.detector.Load().(*Detector)
	return d.HasSensitive(text)
}

// FindFirst 查找第一个敏感词
func (s *SensitiveService) FindFirst(text string) *MatchResult {
	d := s.detector.Load().(*Detector)
	return d.FindFirst(text)
}

// FindAll 查找所有敏感词
func (s *SensitiveService) FindAll(text string) []MatchResult {
	d := s.detector.Load().(*Detector)
	return d.FindAll(text)
}

// Replace 替换敏感词
func (s *SensitiveService) Replace(text string, repl rune) string {
	d := s.detector.Load().(*Detector)
	return d.Replace(text, repl)
}

// Reload 热更新词库
// 构建成功则原子替换，失败不影响旧版本
func (s *SensitiveService) Reload(words []WordInfo, version string) error {
	start := time.Now()

	detector, err := BuildDetector(words)
	if err != nil {
		log.Printf("ERROR: build detector failed, version=%s, cost=%v, err=%v",
			version, time.Since(start), err)
		return err
	}

	s.detector.Store(detector)
	s.version.Store(version)

	// 持久化缓存
	persistLocalCache(words, version)

	log.Printf("INFO: sensitive detector reload success, version=%s, words=%d, nodes=%d, cost=%v",
		version, len(words), len(detector.base), time.Since(start))

	return nil
}

// StartAutoReload 启动定时自动拉取（5 分钟间隔）
// fetchFn 由业务方提供远程词库拉取逻辑
func (s *SensitiveService) StartAutoReload(fetchFn func() ([]WordInfo, string, error)) {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			words, version, err := fetchFn()
			if err != nil {
				log.Printf("WARN: fetch remote word list failed: %v", err)
				continue
			}
			curVersion := s.version.Load().(string)
			if version == curVersion {
				continue
			}
			_ = s.Reload(words, version)
		}
	}()
}

// Detector 获取当前 Detector（用于直接调用）
func (s *SensitiveService) Detector() *Detector {
	return s.detector.Load().(*Detector)
}
