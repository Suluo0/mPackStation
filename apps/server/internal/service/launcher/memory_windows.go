//go:build windows

package launcher

import (
	"syscall"
	"unsafe"
)

// memoryStatusEx 对应 Win32 的 MEMORYSTATUSEX。
//
// 用 syscall 直接调而不是引入 golang.org/x/sys/windows：后者目前只是 sqlite 的
// 间接依赖，为一个结构体把它提升为直接依赖不值得。
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// systemMemoryMB 返回物理内存的总量与可用量（MB）。ok 为 false 表示调用失败。
func systemMemoryMB() (totalMB, availMB uint64, ok bool) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	var st memoryStatusEx
	st.Length = uint32(unsafe.Sizeof(st))
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 {
		return 0, 0, false
	}
	return st.TotalPhys / (1024 * 1024), st.AvailPhys / (1024 * 1024), true
}
