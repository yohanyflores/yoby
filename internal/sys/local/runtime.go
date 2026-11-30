package local

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/download"
)

// DownloadError y ChecksumError se re-exportan desde internal/sys/local para que
// internal/commands pueda mapearlos a códigos de error sin importar internal/sys/download.
type DownloadError = download.DownloadError
type ChecksumError = download.ChecksumError

func installRuntimeStep(ctx context.Context, s plan.RuntimeInstallStep) error {
	// Nunca modificar, actualizar ni borrar una versión ya instalada (ADR-0012).
	if info, err := os.Stat(s.DestDir); err == nil && info.IsDir() {
		return nil
	}

	if err := download.EnsureDownloaded(ctx, s.URL, s.CacheFile, s.Checksum); err != nil {
		return err
	}

	runtimeParent := filepath.Dir(s.DestDir)
	if err := os.MkdirAll(runtimeParent, 0o755); err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp(runtimeParent, ".installing-*")
	if err != nil {
		return err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	if err := extractTarGz(ctx, s.CacheFile, tmpDir, s.StripComponents); err != nil {
		return fmt.Errorf("extraer %s: %w", s.CacheFile, err)
	}

	if len(s.VerifyCmd) > 0 {
		if err := verifyInstalledRuntime(ctx, s.VerifyCmd, s.DestDir, tmpDir, s.ExpectedVersion); err != nil {
			return err
		}
	}

	if err := os.Rename(tmpDir, s.DestDir); err != nil {
		// Si otra instalación terminó justo antes, respetar la existente.
		if info, statErr := os.Stat(s.DestDir); statErr == nil && info.IsDir() {
			return nil
		}
		return err
	}
	cleanupTmp = false
	return nil
}

func extractTarGz(ctx context.Context, archivePath, destDir string, stripComponents int) error {
	args := []string{"-xzf", archivePath, "-C", destDir}
	if stripComponents > 0 {
		args = append(args, "--strip-components="+strconv.Itoa(stripComponents))
	}
	cmd := exec.CommandContext(ctx, "tar", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return fmt.Errorf("tar %v: %w: %s", args, err, detail)
		}
		return fmt.Errorf("tar %v: %w", args, err)
	}
	return nil
}

func verifyInstalledRuntime(ctx context.Context, verifyCmd []string, destDir, stagedDir, expectedVersion string) error {
	args := make([]string, len(verifyCmd))
	cleanDest := filepath.Clean(destDir)
	for i, arg := range verifyCmd {
		if arg == cleanDest {
			args[i] = stagedDir
		} else if rest, ok := strings.CutPrefix(arg, cleanDest+string(os.PathSeparator)); ok {
			args[i] = filepath.Join(stagedDir, rest)
		} else {
			args[i] = arg
		}
	}

	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return fmt.Errorf("verificar runtime (%s): %w: %s", strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("verificar runtime (%s): %w", strings.Join(args, " "), err)
	}
	if expectedVersion != "" {
		got := strings.TrimSpace(stdout.String())
		if got != expectedVersion {
			return fmt.Errorf("versión inesperada del runtime: obtuvo %q, esperaba %q", got, expectedVersion)
		}
	}
	return nil
}
