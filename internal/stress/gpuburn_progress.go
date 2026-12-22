package stress

import (
	"errors"
	"io"
	"regexp"
	"strconv"
)

// progressLinePattern 匹配 gpu_burn 进度行开头的百分比（允许前导空白）。
var progressLinePattern = regexp.MustCompile(`^\s*([0-9]+(?:\.[0-9]+)?)%`)

// progressThresholds 是首条进度行（0 点）之后需要采样的阈值。
var progressThresholds = []float64{25, 50, 75, 100}

// errProgressWriterClosed 表示在 Close 之后继续写入。
var errProgressWriterClosed = errors.New("gpuburn 进度写入器已关闭")

// progressWriter 实时采样 gpu_burn 的 \r 进度流，按 0/25/50/75/100% 阈值各写一条原始进度行；
// 非进度输出按原始字节（含原分隔符）写出，不做任何改动。
type progressWriter struct {
	dst io.Writer

	buf      []byte
	started  bool
	pending  []float64 // 尚未达到的阈值（25/50/75/100）
	wrote100 bool
	// lastUnwritten 是最近一条尚未作为采样点写出的实际进度行；
	// 任何实际进度行被写出后即清空，保证 Close 只补“最后一条实际进度行”。
	lastUnwritten []byte

	// 处理 \r\n：上一分隔符是 \r 且对应进度行时，紧跟的空 \n 不再重复输出换行。
	lastDelim       byte
	lastWasProgress bool

	closed bool
}

func newProgressWriter(dst io.Writer) *progressWriter {
	return &progressWriter{
		dst:     dst,
		pending: append([]float64(nil), progressThresholds...),
	}
}

// Write 缓冲未终结片段，并在收到 \r 或 \n 时立即处理该行输出。
func (w *progressWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, errProgressWriterClosed
	}
	for i, b := range p {
		if b != '\r' && b != '\n' {
			w.buf = append(w.buf, b)
			w.lastDelim = 0
			w.lastWasProgress = false
			continue
		}
		if b == '\n' && w.lastDelim == '\r' && len(w.buf) == 0 && w.lastWasProgress {
			// 进度行的 CRLF 结尾：\r 已输出换行，跳过紧随的 \n。
			w.lastDelim = 0
			w.lastWasProgress = false
			continue
		}
		if b == '\r' && len(w.buf) == 0 {
			// gpu_burn 以 \r 作为进度/Summary 记录的起始帧；空缓冲时的 CR 只是记录起始标记，
			// 不写成裸 CR（内容与分隔符由后续字节正常处理）。
			w.lastDelim = 0
			w.lastWasProgress = false
			continue
		}
		wasProgress, err := w.processSegment(b)
		if err != nil {
			return i + 1, err
		}
		w.lastDelim = b
		w.lastWasProgress = wasProgress
	}
	return len(p), nil
}

// Close 冲刷残留片段；normal 为 true 且尚未写出 100 点时，仅当最后一条实际进度行
// 本身未被采样写出，才把它原样作为 100 点补写（若最后一条已被写出则不回填更早的行）。
// 非正常结束绝不补造。Close 幂等。
func (w *progressWriter) Close(normal bool) error {
	if w.closed {
		return nil
	}
	w.closed = true
	if len(w.buf) > 0 {
		if _, err := w.processSegment(0); err != nil {
			return err
		}
	}
	if normal && !w.wrote100 && len(w.lastUnwritten) > 0 {
		if err := w.writeBytes(w.lastUnwritten); err != nil {
			return err
		}
		if err := w.writeBytes([]byte{'\n'}); err != nil {
			return err
		}
		w.wrote100 = true
		w.lastUnwritten = nil
	}
	return nil
}

// processSegment 处理以 delim（0 表示 EOF 残留片段）结尾的一段内容，返回它是否为进度行。
func (w *progressWriter) processSegment(delim byte) (bool, error) {
	line := w.buf
	w.buf = w.buf[:0]

	if pct, ok := progressPercent(line); ok {
		if err := w.handleProgress(line, pct); err != nil {
			return true, err
		}
		return true, nil
	}

	// 非进度行：原样写出内容与原始分隔符。
	if err := w.writeBytes(line); err != nil {
		return false, err
	}
	if delim != 0 {
		if err := w.writeBytes([]byte{delim}); err != nil {
			return false, err
		}
	}
	return false, nil
}

func progressPercent(line []byte) (float64, bool) {
	m := progressLinePattern.FindSubmatch(line)
	if m == nil {
		return 0, false
	}
	pct, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil {
		return 0, false
	}
	return pct, true
}

// handleProgress 按阈值规则决定是否写出该进度行：首条进度行作为 0 点写一次并推进
// 所有已满足阈值；后续首个达到任一待采样阈值的行原样写出一次并推进所有已满足阈值。
// 每次写出进度行即清空 lastUnwritten，因此 Close 只会补写最后一条实际进度行。
func (w *progressWriter) handleProgress(line []byte, pct float64) error {
	shouldWrite := false
	if !w.started {
		w.started = true
		shouldWrite = true
		w.advanceThresholds(pct)
	} else if w.hasPendingAtOrBelow(pct) {
		shouldWrite = true
		w.advanceThresholds(pct)
	}
	if !shouldWrite {
		w.lastUnwritten = append(w.lastUnwritten[:0], line...)
		return nil
	}
	if err := w.writeBytes(line); err != nil {
		return err
	}
	if err := w.writeBytes([]byte{'\n'}); err != nil {
		return err
	}
	// 该实际进度行已写出，不能再把更早的未采样行当作最后一条补写。
	w.lastUnwritten = nil
	return nil
}

func (w *progressWriter) hasPendingAtOrBelow(pct float64) bool {
	for _, threshold := range w.pending {
		if pct >= threshold {
			return true
		}
	}
	return false
}

func (w *progressWriter) advanceThresholds(pct float64) {
	kept := w.pending[:0]
	for _, threshold := range w.pending {
		if pct >= threshold {
			if threshold >= 100 {
				w.wrote100 = true
			}
			continue
		}
		kept = append(kept, threshold)
	}
	w.pending = kept
}

func (w *progressWriter) writeBytes(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	n, err := w.dst.Write(b)
	if err != nil {
		return err
	}
	if n < len(b) {
		return io.ErrShortWrite
	}
	return nil
}
