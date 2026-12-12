package testprocess

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
)

// PreserveGoCache resolves Go paths before TestMain changes HOME.
func PreserveGoCache() error {
	out, err := exec.Command("go", "env", "-json", "GOPATH", "GOMODCACHE").Output()
	if err != nil {
		return fmt.Errorf("resolve Go cache paths: %w", err)
	}
	var paths struct {
		GOPATH     string
		GOMODCACHE string
	}
	if err := json.Unmarshal(out, &paths); err != nil {
		return fmt.Errorf("decode Go cache paths: %w", err)
	}
	if paths.GOPATH == "" || paths.GOMODCACHE == "" {
		return fmt.Errorf("Go returned an empty GOPATH or GOMODCACHE")
	}
	if err := os.Setenv("GOPATH", paths.GOPATH); err != nil {
		return err
	}
	return os.Setenv("GOMODCACHE", paths.GOMODCACHE)
}
