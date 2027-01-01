package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Check reports why this copy of Bastion cannot be replaced, if so.
func Check() error {
	app, err := bundle()
	if err != nil {
		return err
	}
	return checkBundle(app)
}

// bundle is the "Bastion Terminal.app" that is running.
func bundle() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "", err
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe))) // X.app/Contents/MacOS/BastionTerminal
	if !strings.HasSuffix(app, ".app") {
		return "", &Error{Msg: "Bastion Terminal запущен не как обычное приложение, поэтому не может обновить себя сам.", Hint: "Скачайте новую версию со страницы на GitHub."}
	}
	return app, nil
}

func checkBundle(app string) error {
	// macOS runs an app opened straight from "Downloads" from a hidden
	// read-only copy; replacing that copy would change nothing.
	if strings.Contains(app, "/AppTranslocation/") {
		return &Error{Msg: "Bastion Terminal открыт из папки, в которой macOS не даёт его обновить.", Hint: "Закройте Bastion Terminal, перетащите его в «Программы», откройте оттуда и обновите."}
	}
	tmp, err := os.MkdirTemp(filepath.Dir(app), stagingName)
	if err != nil {
		return noAccess(app, err)
	}
	return os.Remove(tmp)
}

const stagingName = ".bastion-update-*"

func noAccess(app string, err error) error {
	return &Error{
		Msg:  "Нет прав заменить Bastion Terminal в папке «" + filepath.Dir(app) + "».",
		Hint: "Скачайте новую версию со страницы на GitHub и перетащите её в «Программы» сами.",
		Raw:  err.Error(),
	}
}

// Install puts the downloaded version in place of the running one and leaves
// a helper that opens it once this process ends. The caller has to quit right
// after. If anything goes wrong, the old version stays where it was.
func Install(file, version string) error {
	app, err := bundle()
	if err != nil {
		return err
	}
	old, err := replace(app, file, version)
	if err != nil {
		return err
	}
	return reopen(app, old, os.Getpid())
}

// replace swaps app for the one in the archive and returns the folder that
// holds the previous one.
func replace(app, file, version string) (old string, err error) {
	if err := checkBundle(app); err != nil {
		return "", err
	}
	// Next to the app, so that putting it in place is a rename on one disk.
	dir, err := os.MkdirTemp(filepath.Dir(app), stagingName)
	if err != nil {
		return "", noAccess(app, err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir) // "" removes nothing
		}
	}()
	fresh := filepath.Join(dir, "Bastion Terminal.app")
	if err := run("/usr/bin/ditto", "-x", "-k", file, dir); err != nil {
		return "", broken(err)
	}
	got, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", filepath.Join(fresh, "Contents", "Info.plist")).Output()
	if err != nil {
		return "", broken(err)
	}
	if v := strings.TrimSpace(string(got)); v != version {
		return "", broken(fmt.Errorf("в архиве версия %s вместо %s", v, version))
	}
	if err := run("/usr/bin/codesign", "--verify", "--deep", "--strict", fresh); err != nil {
		return "", broken(err)
	}
	prev := filepath.Join(dir, "previous.app")
	if err := os.Rename(app, prev); err != nil {
		return "", noAccess(app, err)
	}
	if err := os.Rename(fresh, app); err != nil {
		if back := os.Rename(prev, app); back != nil {
			// Keep dir: it holds the only copy.
			kept := dir
			dir = ""
			return "", &Error{Msg: "Не удалось поставить новую версию и вернуть прежнюю.", Hint: "Прежняя лежит здесь: " + filepath.Join(kept, "previous.app"), Raw: errors.Join(err, back).Error()}
		}
		return "", noAccess(app, err)
	}
	return dir, nil
}

func broken(err error) error {
	return &Error{Msg: "Архив с новой версией не открылся, прежняя версия осталась на месте.", Hint: "Попробуйте ещё раз или скачайте её со страницы на GitHub.", Raw: err.Error()}
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// reopenScript waits for the process $1 to end (a minute at most), opens the
// app $2 and removes the folder $3 with the previous version. "open" would
// drop the BASTION_* variables, so with them the program is started directly.
const reopenScript = `i=0
while kill -0 "$1" 2>/dev/null && [ $i -lt 300 ]; do sleep 0.2; i=$((i+1)); done
rm -rf "$3"
if env | grep -q '^BASTION_'; then exec "$2/Contents/MacOS/BastionTerminal"; fi
exec /usr/bin/open "$2"`

func reopen(app, old string, pid int) error {
	cmd := exec.Command("/bin/sh", "-c", reopenScript, "sh", strconv.Itoa(pid), app, old)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // outlives this process
	if err := cmd.Start(); err != nil {
		return &Error{Msg: "Новая версия установлена, но не открылась сама.", Hint: "Закройте Bastion Terminal и откройте его снова.", Raw: err.Error()}
	}
	return cmd.Process.Release()
}
