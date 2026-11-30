package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCheckAvailableMissingDockerBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := CheckAvailable(context.Background())
	if err == nil {
		t.Fatal("esperaba error cuando docker no está en el PATH")
	}
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("esperaba ErrUnavailable, obtuvo: %v", err)
	}
}

func TestParseInspectOutput(t *testing.T) {
	raw := `[
		{
			"Id": "abc123",
			"Image": "sha256:derived",
			"State": {"Status": "running", "Running": true},
			"Config": {"Labels": {"yoby.workspace": "api-fix", "yoby.image": "sha256:base", "yoby.config": "deadbeef"}},
			"HostConfig": {"RestartPolicy": {"Name": "no"}}
		}
	]`
	got, err := parseInspectOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseInspectOutput falló: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, esperaba 1", len(got))
	}
	c := got[0]
	if c.ID != "abc123" || c.ImageID != "sha256:derived" || !c.Running || c.Status != "running" || c.RestartPolicy != "no" {
		t.Fatalf("ContainerInfo inesperado: %+v", c)
	}
	if c.Labels["yoby.image"] != "sha256:base" || c.Labels["yoby.config"] != "deadbeef" {
		t.Fatalf("etiquetas inesperadas: %+v", c.Labels)
	}
}

func TestIntegrationDockerAdapter(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	ctx := context.Background()
	if err := CheckAvailable(ctx); err != nil {
		t.Skipf("Docker no disponible: %v", err)
	}

	const imageRef = "localhost/yoby/experience:dev"
	imgID, err := InspectImageID(ctx, imageRef)
	if err != nil {
		t.Fatalf("InspectImageID(%q) falló (ejecuta experience/build.sh antes): %v", imageRef, err)
	}
	if !strings.HasPrefix(imgID, "sha256:") {
		t.Errorf("ID de imagen inesperado: %q", imgID)
	}

	if _, err := InspectImageID(ctx, "localhost/yoby/no-existe:never"); !errors.Is(err, ErrImageMissing) {
		t.Errorf("imagen ausente debía devolver ErrImageMissing, obtuvo: %v", err)
	}

	wsLabel := fmt.Sprintf("docker-test-%d", time.Now().UnixNano())
	createCmd := exec.CommandContext(ctx, "docker", "create",
		"--label", "yoby.workspace="+wsLabel,
		"--label", "yoby.project=test",
		"--label", "yoby.owner=1000",
		"--label", "yoby.image="+imgID,
		"--label", "yoby.config=testhash",
		imageRef, "sleep", "30",
	)
	out, err := createCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker create falló: %v\n%s", err, out)
	}
	cid := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", cid).Run()
	})

	labels := map[string]string{
		"yoby.workspace": wsLabel,
		"yoby.project":   "test",
		"yoby.owner":     "1000",
	}
	found, err := FindContainersByLabels(ctx, labels)
	if err != nil {
		t.Fatalf("FindContainersByLabels falló: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("esperaba 1 contenedor, obtuvo %d", len(found))
	}
	if found[0].ID != cid {
		t.Errorf("ID = %q, esperaba %q", found[0].ID, cid)
	}
	if found[0].Running {
		t.Errorf("el contenedor recién creado no debía estar corriendo")
	}
	if found[0].Labels["yoby.image"] != imgID || found[0].Labels["yoby.config"] != "testhash" {
		t.Errorf("etiquetas inesperadas: %+v", found[0].Labels)
	}
	if found[0].RestartPolicy != "" && found[0].RestartPolicy != "no" {
		t.Errorf("política de reinicio inesperada: %q", found[0].RestartPolicy)
	}

	if startOut, err := exec.CommandContext(ctx, "docker", "start", cid).CombinedOutput(); err != nil {
		t.Fatalf("docker start falló: %v\n%s", err, startOut)
	}
	found, err = FindContainersByLabels(ctx, labels)
	if err != nil {
		t.Fatalf("FindContainersByLabels tras start falló: %v", err)
	}
	if len(found) != 1 || !found[0].Running {
		t.Errorf("esperaba contenedor corriendo tras start, obtuvo: %+v", found)
	}
}
