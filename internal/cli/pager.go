package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// paginate 按 pageSize 行一页输出 text；每页后等待输入：
// Enter/其他内容继续下一页，q/Q 退出，EOF 时直接输出剩余内容。
func paginate(out io.Writer, in io.Reader, text string, pageSize int) bool {
	if pageSize < 1 {
		pageSize = 1
	}
	lines := splitLinesKeepNewline(text)
	if len(lines) <= pageSize {
		io.WriteString(out, text)
		return false
	}

	reader := bufio.NewReader(in)
	for start := 0; start < len(lines); {
		end := start + pageSize
		if end > len(lines) {
			end = len(lines)
		}
		for _, line := range lines[start:end] {
			io.WriteString(out, line)
		}
		if end == len(lines) {
			break
		}
		fmt.Fprint(out, "\n-- 按 Enter 下一页 / q 退出 --\n")
		reply, err := reader.ReadString('\n')
		if err != nil && len(reply) == 0 {
			for _, line := range lines[end:] {
				io.WriteString(out, line)
			}
			return false
		}
		if strings.EqualFold(strings.TrimSpace(reply), "q") {
			return true
		}
		start = end
	}
	return false
}

func splitLinesKeepNewline(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// writePagedOutput 在真实终端且未禁用分页时启用分页，否则直接完整输出。
func writePagedOutput(out io.Writer, in io.Reader, text string, noPager bool) {
	if noPager {
		io.WriteString(out, text)
		return
	}
	f, ok := out.(*os.File)
	if !ok || !fileIsTerminal(f) || in == nil {
		io.WriteString(out, text)
		return
	}
	pageSize := terminalHeight(f) - 2
	if pageSize < 1 {
		pageSize = 1
	}
	paginate(out, in, text, pageSize)
}

func fileIsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func terminalHeight(f *os.File) int {
	ws := &winsize{}
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(ws)),
	)
	if errno != 0 || ws.Row == 0 {
		return 24
	}
	return int(ws.Row)
}
