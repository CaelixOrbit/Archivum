// Package chunk 将知识正文或文件解析正文拆成可定位的文本片段。
package chunk

import "unicode"

const (
	maxLength = 800
	overlap   = 80
)

type Chunk struct {
	Content string
	// Start 和 End 是原始正文中从 0 开始的 Unicode 码点偏移，范围为 [Start, End)。
	Start int
	End   int
}

// Split 在自然边界处切分，保留少量上下文并跳过空白片段。
func Split(text string) []Chunk {
	r := []rune(text)
	for len(r) > 0 && unicode.IsSpace(r[len(r)-1]) {
		r = r[:len(r)-1]
	}
	var chunks []Chunk
	for start := 0; start < len(r); {
		if unicode.IsSpace(r[start]) {
			start++
			continue
		}
		end := len(r)
		if len(r)-start > maxLength {
			end = start + boundary(r[start:start+maxLength])
		}
		stop := end
		for stop > start && unicode.IsSpace(r[stop-1]) {
			stop--
		}
		// 大段空白可能让本段只剩上次的重叠文本。
		if len(chunks) == 0 || stop > chunks[len(chunks)-1].End {
			chunks = append(chunks, Chunk{Content: string(r[start:stop]), Start: start, End: stop})
		}
		if end == len(r) {
			break
		}
		start = end - overlap
	}
	return chunks
}

// 只在窗口后半段寻找切点，依次优先换行、句末和词间空白。
func boundary(window []rune) int {
	sentence, space := 0, 0
	for i := len(window) - 1; i >= len(window)/2; i-- {
		switch window[i] {
		case '\n', '\r':
			return i + 1
		case '。', '！', '？', '!', '?', '.':
			if sentence == 0 && (window[i] != '.' || i+1 == len(window) || unicode.IsSpace(window[i+1])) {
				sentence = i + 1
			}
		default:
			if space == 0 && unicode.IsSpace(window[i]) {
				space = i + 1
			}
		}
	}
	if sentence != 0 {
		return sentence
	}
	if space != 0 {
		return space
	}
	return len(window)
}
