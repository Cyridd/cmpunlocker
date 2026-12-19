package hxcore

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Gen3StatusPath returns %ProgramData%\40HXUnlock\gen3_status.txt, written by
// the SYSTEM logon task and readable by regular users.
func Gen3StatusPath() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "40HXUnlock", "gen3_status.txt")
}

// WriteGen3Status records the latest PCIe Gen3 activation result.
func WriteGen3Status(text string) error {
	p := Gen3StatusPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	head := "==== 40HX Gen3 task status " + time.Now().Format("2006-01-02 15:04:05") + " ====\n"
	return os.WriteFile(p, []byte(head+text+"\n"), 0o644)
}

// ReadGen3Status returns the saved Gen3 task status, or "" when absent.
func ReadGen3Status() string {
	b, err := os.ReadFile(Gen3StatusPath())
	if err != nil {
		return ""
	}
	return string(b)
}

// TaskInfo queries a scheduled task by name and falls back to checking the
// task XML under %SystemRoot%\System32\Tasks to avoid schtasks locale races.
func TaskInfo(name string) (bool, string, string) {
	out, err := RunOut("schtasks.exe", "/query", "/tn", name, "/fo", "LIST", "/v")
	status, lastResult := "", ""
	if err == nil || out != "" {
		for _, ln := range strings.Split(out, "\n") {
			t := strings.TrimSpace(ln)
			low := strings.ToLower(t)
			switch {
			case strings.HasPrefix(low, "status:"),
				strings.HasPrefix(t, "模式:"), strings.HasPrefix(t, "状态:"):
				status = strings.TrimSpace(t[strings.Index(t, ":")+1:])
			case strings.HasPrefix(low, "last result:"),
				strings.HasPrefix(t, "上次结果:"), strings.HasPrefix(t, "上次运行结果:"):
				lastResult = strings.TrimSpace(t[strings.Index(t, ":")+1:])
			}
		}
		if status == "" {
			for _, ln := range strings.Split(out, "\n") {
				t := strings.TrimSpace(ln)
				if strings.HasPrefix(t, "计划任务状态:") || strings.HasPrefix(strings.ToLower(t), "scheduled task state:") {
					status = strings.TrimSpace(t[strings.Index(t, ":")+1:])
					break
				}
			}
		}
		if lastResult == "" {
			for _, ln := range strings.Split(out, "\n") {
				t := strings.TrimSpace(ln)
				if i := strings.Index(t, "结果:"); i >= 0 {
					lastResult = strings.TrimSpace(t[i+len("结果:"):])
					break
				}
			}
		}
	}
	if status != "" || lastResult != "" ||
		strings.Contains(out, "TaskName") || strings.Contains(out, "任务名") ||
		taskXMLExists(name) {
		if status == "" {
			status = T("Registered", "Зарегистрировано", "已注册")
		}
		return true, status, lastResult
	}
	return false, "", ""
}

func taskXMLExists(name string) bool {
	sysroot := os.Getenv("SystemRoot")
	if sysroot == "" {
		sysroot = `C:\Windows`
	}
	p := filepath.Join(sysroot, "System32", "Tasks", name)
	_, err := os.Stat(p)
	return err == nil
}
