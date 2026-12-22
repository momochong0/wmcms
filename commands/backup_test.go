package commands

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBackupAndRestoreCLI(t *testing.T) {
	base, _, errOut := isolateCmdEnv(t)
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("BACKUP_DIR", dir)
	t.Setenv("BACKUP_DAILY", "false")
	for _, cmd := range []string{"migrate", "db:backup"} {
		if DispatchRun(ctx, base, cmd) != 0 {
			t.Fatalf("%s: %s", cmd, errOut.String())
		}
	}
	paths, err := filepath.Glob(filepath.Join(dir, "manual-*.sqlite"))
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	dst := filepath.Join(dir, "copy.sqlite")
	if DispatchRun(ctx, base, "db:restore", "--from", paths[0], "--to", dst) != 0 {
		t.Fatal(errOut.String())
	}
	if DispatchRun(ctx, base, "db:restore", "--from", paths[0], "--to", dst) == 0 {
		t.Fatal("不应覆盖恢复目标")
	}
}
