package timer

// Notice 在 Linux 上通过 Server酱发送通知。
func Notice(title, msg string) error {
	return serverChan(title, msg)
}
