package hxcore

import (
	"os"
	"path/filepath"
	"time"
)

// Gen3StatusPath is shared by manual requests and older installer versions.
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
	head := "==== 40HX PCIe request status " + time.Now().Format("2006-01-02 15:04:05") + " ====\n"
	return os.WriteFile(p, []byte(head+text+"\n"), 0o644)
}

// ReadGen3Status returns the last saved PCIe result, or "" when absent.
func ReadGen3Status() string {
	b, err := os.ReadFile(Gen3StatusPath())
	if err != nil {
		return ""
	}
	return string(b)
}
