package wordfilter

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// ============================================================
// 构建性能测试
// ============================================================

func BenchmarkBuild10k(b *testing.B)     { benchmarkBuild(b, 10000) }
func BenchmarkBuild50k(b *testing.B)     { benchmarkBuild(b, 50000) }
func BenchmarkBuild100k(b *testing.B)    { benchmarkBuild(b, 100000) }

func benchmarkBuild(b *testing.B, n int) {
	words := generateBenchWords(n)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d, err := BuildDetector(words)
		if err != nil {
			b.Fatal(err)
		}
		_ = d
	}
}

// ============================================================
// 查询性能测试
// ============================================================

type benchCase struct {
	name string
	text string
}

func benchmarkDetect(b *testing.B, d *Detector, texts []string) {
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		d.HasSensitive(texts[i%len(texts)])
	}
}

func BenchmarkHasSensitive10k_50t(b *testing.B) {
	benchHasSensitive(b, 10000, 50)
}

func BenchmarkHasSensitive10k_200t(b *testing.B) {
	benchHasSensitive(b, 10000, 200)
}

func BenchmarkHasSensitive100k_50t(b *testing.B) {
	benchHasSensitive(b, 100000, 50)
}

func BenchmarkHasSensitive100k_200t(b *testing.B) {
	benchHasSensitive(b, 100000, 200)
}

func benchHasSensitive(b *testing.B, wordCount, textLen int) {
	words := generateBenchWords(wordCount)
	d, err := BuildDetector(words)
	if err != nil {
		b.Fatal(err)
	}

	texts := make([]string, 100)
	for i := range texts {
		texts[i] = benchTextMixed(textLen)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		d.HasSensitive(texts[i%len(texts)])
	}
}

// ============================================================
// FindAll 性能测试
// ============================================================

func BenchmarkFindAll10k_200t(b *testing.B) {
	benchFindAll(b, 10000, 200)
}

func BenchmarkFindAll100k_200t(b *testing.B) {
	benchFindAll(b, 100000, 200)
}

func benchFindAll(b *testing.B, wordCount, textLen int) {
	words := generateBenchWords(wordCount)
	d, err := BuildDetector(words)
	if err != nil {
		b.Fatal(err)
	}

	texts := make([]string, 100)
	for i := range texts {
		texts[i] = benchTextDirty(textLen, words)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		d.FindAll(texts[i%len(texts)])
	}
}

// ============================================================
// Replace 性能测试
// ============================================================

func BenchmarkReplace10k_200t(b *testing.B) {
	benchReplace(b, 10000, 200)
}

func BenchmarkReplace100k_200t(b *testing.B) {
	benchReplace(b, 100000, 200)
}

func benchReplace(b *testing.B, wordCount, textLen int) {
	words := generateBenchWords(wordCount)
	d, err := BuildDetector(words)
	if err != nil {
		b.Fatal(err)
	}

	texts := make([]string, 100)
	for i := range texts {
		texts[i] = benchTextDirty(textLen, words)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		d.Replace(texts[i%len(texts)], '*')
	}
}

// ============================================================
// 并发安全测试
// ============================================================

func BenchmarkConcurrentHasSensitive(b *testing.B) {
	words := generateBenchWords(50000)
	d, err := BuildDetector(words)
	if err != nil {
		b.Fatal(err)
	}

	texts := make([]string, 1000)
	for i := range texts {
		texts[i] = benchTextMixed(100)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			d.HasSensitive(texts[i%len(texts)])
			i++
		}
	})
}

func BenchmarkConcurrentFindAll(b *testing.B) {
	words := generateBenchWords(50000)
	d, err := BuildDetector(words)
	if err != nil {
		b.Fatal(err)
	}

	texts := make([]string, 1000)
	for i := range texts {
		texts[i] = benchTextDirty(200, words)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			d.FindAll(texts[i%len(texts)])
			i++
		}
	})
}

// ============================================================
// 热更新测试
// ============================================================

func BenchmarkHotReload(b *testing.B) {
	svc, err := NewSensitiveService("")
	if err != nil {
		b.Skip("no local file for service init, skip")
	}

	words := generateBenchWords(50000)
	text := benchTextMixed(100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// 模拟热更新不影响查询
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = svc.Reload(words, fmt.Sprintf("v%d", i))
		}()
		go func() {
			defer wg.Done()
			svc.HasSensitive(text)
		}()
		wg.Wait()
	}
}

// ============================================================
// 内存占用测量
// ============================================================

func TestMemoryUsage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping memory test in short mode")
	}

	sizes := []int{10000, 50000, 100000}
	for _, n := range sizes {
		words := generateBenchWords(n)
		d, err := BuildDetector(words)
		if err != nil {
			t.Fatal(err)
		}

		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)

		// 估算 Detector 内存
		detSize := len(d.base)*4 + len(d.check)*4 + len(d.fail)*4 +
			len(d.outputIdx)*4 + len(d.outputData)*4
		wordsSize := 0
		for _, w := range d.words {
			wordsSize += len(w.Word) + 12 // 字符串头 + Category + Level
		}

		t.Logf("词库 %d: base=%d check=%d fail=%d outputIdx=%d outputData=%d",
			n, len(d.base), len(d.check), len(d.fail), len(d.outputIdx), len(d.outputData))
		t.Logf("  估算: detArray=%.2fMB words=%.2fKB total≈%.2fMB",
			float64(detSize)/1024/1024,
			float64(wordsSize)/1024,
			float64(detSize+wordsSize)/1024/1024)
	}
}

// ============================================================
// 集成压测 — 输出完整报告
// ============================================================

func TestBenchmarkReport(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping benchmark report generation in short mode")
	}

	report := "# wordFilter 压测报告\n\n"
	report += fmt.Sprintf("> 生成时间: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	report += "> 运行环境: " + runtime.GOOS + " " + runtime.GOARCH + "\n"
	report += fmt.Sprintf("> Go 版本: %s\n", runtime.Version())
	report += fmt.Sprintf("> CPU: %d 核\n\n", runtime.NumCPU())

	// 1. 构建性能
	report += "## 1. 构建性能\n\n"
	report += "| 词库规模 | 构建时间/op |\n"
	report += "|---------|------------|\n"

	for _, n := range []int{10000, 50000, 100000} {
		words := generateBenchWords(n)
		start := time.Now()
		d, err := BuildDetector(words)
		cost := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		_ = d
		report += fmt.Sprintf("| %d | %v |\n", n, cost)
	}
	report += "\n"

	// 2. 查询性能
	report += "## 2. 查询性能\n\n"
	report += "| 场景 | 词库 | 文本长度 | 耗时/op |\n"
	report += "|------|------|---------|--------|\n"

	cases := []struct {
		desc     string
		words    int
		textLen  int
		dirty    bool
	}{
		{"HasSensitive(纯净文本)", 10000, 50, false},
		{"HasSensitive(纯净文本)", 10000, 200, false},
		{"HasSensitive(纯净文本)", 100000, 50, false},
		{"HasSensitive(纯净文本)", 100000, 200, false},
		{"FindAll(含敏感词)", 10000, 200, true},
		{"FindAll(含敏感词)", 100000, 200, true},
		{"Replace(含敏感词)", 10000, 200, true},
		{"Replace(含敏感词)", 100000, 200, true},
	}

	for _, c := range cases {
		words := generateBenchWords(c.words)
		d, err := BuildDetector(words)
		if err != nil {
			t.Fatal(err)
		}

		text := benchTextMixed(c.textLen)
		if c.dirty {
			text = benchTextDirty(c.textLen, words)
		}

		var elapsed time.Duration
		iterations := 10000
		for i := 0; i < iterations; i++ {
			start := time.Now()
			switch c.desc[:3] {
			case "Has":
				d.HasSensitive(text)
			case "Fin":
				d.FindAll(text)
			case "Rep":
				d.Replace(text, '*')
			}
			elapsed += time.Since(start)
		}
		avg := elapsed / time.Duration(iterations)
		report += fmt.Sprintf("| %s | %d | %d | %v |\n", c.desc, c.words, c.textLen, avg)
	}
	report += "\n"

	// 3. 并发性能
	report += "## 3. 并发性能\n\n"
	report += "| 场景 | 词库 5万 | 文本 100 字 |\n"
	report += "|------|---------|------------|\n"

	words := generateBenchWords(50000)
	d, err := BuildDetector(words)
	if err != nil {
		t.Fatal(err)
	}

	texts := make([]string, 1000)
	for i := range texts {
		texts[i] = benchTextMixed(100)
	}

	for _, goroutines := range []int{1, 4, 8, 16, 32} {
		count := 0
		target := 50000
		start := time.Now()

		var wg sync.WaitGroup
		ch := make(chan int, 1000)
		for i := 0; i < goroutines; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range ch {
					d.HasSensitive(texts[count%len(texts)])
				}
			}()
		}

		for count < target {
			ch <- count
			count++
		}
		close(ch)
		wg.Wait()
		elapsed := time.Since(start)

		opsPerSec := float64(target) / elapsed.Seconds()
		report += fmt.Sprintf("| %d goroutines | %d 词 | %d 字 | %.0f ops/s |\n",
			goroutines, 50000, 100, opsPerSec)
	}
	report += "\n"

	// 4. 内存占用
	report += "## 4. 内存占用\n\n"
	report += "| 词库规模 | base数组 | check数组 | fail数组 | output数组 | 估算总量 |\n"
	report += "|---------|---------|----------|---------|-----------|---------|\n"

	for _, n := range []int{10000, 50000, 100000} {
		w := generateBenchWords(n)
		det, err := BuildDetector(w)
		if err != nil {
			t.Fatal(err)
		}
		total := len(det.base)*4 + len(det.check)*4 + len(det.fail)*4 +
			len(det.outputIdx)*4 + len(det.outputData)*4
		report += fmt.Sprintf("| %d | %d (%.1fMB) | %d (%.1fMB) | %d (%.1fMB) | %d+%d (%.1fMB) | %.1fMB |\n",
			n,
			len(det.base), float64(len(det.base)*4)/1024/1024,
			len(det.check), float64(len(det.check)*4)/1024/1024,
			len(det.fail), float64(len(det.fail)*4)/1024/1024,
			len(det.outputIdx), len(det.outputData), float64((len(det.outputIdx)+len(det.outputData))*4)/1024/1024,
			float64(total)/1024/1024)
	}
	report += "\n"

	t.Log("\n\n" + report + "\n")
}
