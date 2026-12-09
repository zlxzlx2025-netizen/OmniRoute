//go:build unix

package main

import (
	"log/slog"
	"syscall"
)

// raiseFileLimit 提高文件句柄上限：模拟集群要监听 2000 个端口，还要维持大量连接。
func raiseFileLimit() {
	var lim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim); err != nil {
		return
	}
	want := uint64(65536)
	if lim.Max < want {
		want = lim.Max
	}
	if lim.Cur >= want {
		return
	}
	lim.Cur = want
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &lim); err != nil {
		slog.Warn("无法提高文件句柄上限，2000 个实例可能无法全部启动", "err", err)
		return
	}
	slog.Info("文件句柄上限已提高", "limit", want)
}
