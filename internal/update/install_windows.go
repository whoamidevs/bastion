package update

import "os/exec"

// Check reports why this copy of Bastion cannot be replaced, if so.
func Check() error { return nil }

// Install starts the downloaded installer, which waits for Bastion to close,
// replaces it and opens it again. The caller has to quit right after.
func Install(file, version string) error {
	// /UPDATE: no questions, only the progress (see project.nsi).
	cmd := exec.Command(file, "/UPDATE")
	if err := cmd.Start(); err != nil {
		return &Error{
			Msg:  "Windows не дала запустить установщик новой версии.",
			Hint: "Возможно, его остановил антивирус. Скачайте новую версию со страницы на GitHub и установите её сами.",
			Raw:  err.Error(),
		}
	}
	return cmd.Process.Release()
}
