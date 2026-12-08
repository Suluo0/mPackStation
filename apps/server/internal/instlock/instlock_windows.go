//go:build windows

package instlock

import "syscall"

// processAlive 在 Windows 上通过 OpenProcess 探测进程是否存在。
// os.FindProcess 在 Windows 上不会校验进程存在性，Signal(0) 也不可用，
// 因此必须用 syscall。已退出进程仍可能因外部持有句柄而保留内核对象，
// OpenProcess 成功不能证明存活；非阻塞等待区分运行中与已退出。
func processAlive(pid int) bool {
	const processQueryLimitedInformation = 0x1000
	const synchronize = 0x00100000
	h, err := syscall.OpenProcess(processQueryLimitedInformation|synchronize, false, uint32(pid))
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED // 不把无权查询的活进程当作 stale。
	}
	defer syscall.CloseHandle(h)
	state, err := syscall.WaitForSingleObject(h, 0)
	if err != nil {
		return true
	} // 无法确定时保守保留单实例保护。
	return state != syscall.WAIT_OBJECT_0
}
