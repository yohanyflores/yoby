package workspace

import (
	"reflect"
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func TestServiceContainerState(t *testing.T) {
	seven := 7
	for name, c := range map[string]struct {
		c     *ServiceContainer
		state string
		code  *int
	}{
		"sin contenedor":  {nil, ServiceStopped, nil},
		"sin healthcheck": {&ServiceContainer{Running: true}, ServiceRunning, nil},
		"sano":            {&ServiceContainer{Running: true, Health: "healthy"}, ServiceRunning, nil},
		"arrancando":      {&ServiceContainer{Running: true, Health: "starting"}, ServiceStarting, nil},
		"enfermo":         {&ServiceContainer{Running: true, Health: "unhealthy"}, ServiceFailed, nil},
		"terminó bien":    {&ServiceContainer{}, ServiceStopped, nil},
		"docker stop":     {&ServiceContainer{ExitCode: 143}, ServiceStopped, nil},
		"docker kill":     {&ServiceContainer{ExitCode: 137}, ServiceStopped, nil},
		"terminó con 7":   {&ServiceContainer{ExitCode: 7}, ServiceFailed, &seven},
	} {
		if state, code := c.c.State(); state != c.state || !reflect.DeepEqual(code, c.code) {
			t.Errorf("%s = %s, %v", name, state, code)
		}
	}
}

func serviceSet(names ...string) Services {
	var set Services
	for _, n := range names {
		set.list = append(set.list, Service{name: n, mounts: []serviceMount{{Volume: n + "-d"}}, hash: "h"})
	}
	return set
}

func TestServicesStateOwnersAndData(t *testing.T) {
	const p = "yoby-1-ws"
	mine := map[string]string{LabelServiceRoot: "r", LabelServicePassword: "id", LabelServiceConfig: "h"}
	vol := func(name, service string, labels map[string]string) ServiceVolume {
		l := map[string]string{LabelService: service}
		for k, v := range labels {
			l[k] = v
		}
		return ServiceVolume{Name: name, Labels: l}
	}
	set := serviceSet("a", "b", "c")
	st := ServicesState{RootHash: "r",
		Containers: []ServiceContainer{
			{ID: "1", Service: "a", Running: true, Labels: mine, Volumes: []string{ServiceVolumeName(p, "a-d")}},
			// Uno de antes, solo con un volumen anónimo de su imagen.
			{ID: "2", Service: "viejo", Labels: mine, Volumes: []string{"0a1b"}},
			{ID: "3", Service: "c", Running: true, Labels: mine},
		},
		Volumes: []ServiceVolume{vol(ServiceVolumeName(p, "a-d"), "a", mine), vol(ServiceVolumeName(p, "b-d"), "b", map[string]string{LabelServiceRoot: "r", LabelServicePassword: "otra"})},
	}
	if f := st.Foreign(); f != nil {
		t.Errorf("Foreign = %v", f)
	}
	if l := st.Leftovers([]string{"a", "b", "c"}); !slices.Equal(l, []string{"viejo"}) {
		t.Errorf("Leftovers = %v", l)
	}
	if d := st.WithData(); !slices.Equal(d, []string{"a", "b", "viejo"}) {
		t.Errorf("WithData = %v", d)
	}
	if s := st.StaleData(set, p, ServicesSecret{ID: "id"}); !reflect.DeepEqual(s, map[string]bool{"b": true}) {
		t.Errorf("StaleData = %v", s)
	}
	a, _ := set.Get("a")
	if a.Outdated(st.Container("a")) || a.Outdated(nil) || !a.Outdated(&ServiceContainer{Labels: map[string]string{}}) {
		t.Error("Outdated")
	}

	// Apagar va al revés de cómo se encienden; sin nombres, todos.
	stop, names := st.PlanStopServices(nil, []string{"a", "b", "c"})
	if want := []plan.Step{plan.ContainerStopStep{Container: "3"}, plan.ContainerStopStep{Container: "1"}}; !reflect.DeepEqual(stop.Steps, want) || !slices.Equal(names, []string{"a", "c"}) {
		t.Errorf("apagar = %v, %v", stop.Steps, names)
	}
	root := map[string]string{LabelServiceRoot: "r"}
	if want := []plan.Step{
		plan.ContainerRemoveStep{Container: "1", Volumes: true}, plan.ContainerRemoveStep{Container: "2", Volumes: true}, plan.ContainerRemoveStep{Container: "3", Volumes: true},
		plan.VolumeRemoveStep{Volume: ServiceVolumeName(p, "a-d"), Labels: root}, plan.VolumeRemoveStep{Volume: ServiceVolumeName(p, "b-d"), Labels: root},
	}; !reflect.DeepEqual(st.PlanDeleteServices().Steps, want) {
		t.Errorf("borrar = %v", st.PlanDeleteServices().Steps)
	}

	r, found := st.PlanReset(set, p, "a")
	if want := []plan.Step{plan.ContainerRemoveStep{Container: "1", Volumes: true}, plan.VolumeRemoveStep{Volume: ServiceVolumeName(p, "a-d"), Labels: root}}; !found || !r.Running || !reflect.DeepEqual(r.Plan("r").Steps, want) {
		t.Errorf("vaciar a = %+v", r)
	}
	// Uno que ya no está declarado también se vacía; uno que no existe, no.
	if r, found = st.PlanReset(set, p, "viejo"); !found || r.Container != "2" || len(r.Volumes) != 0 {
		t.Errorf("vaciar viejo = %+v, %v", r, found)
	}
	if _, found = st.PlanReset(set, p, "nada"); found {
		t.Error("encontró uno que no existe")
	}
	// Un volumen que usa otro, declarado o en marcha, no se borra.
	shared := set
	shared.list = append(slices.Clone(set.list), Service{name: "z", mounts: []serviceMount{{Volume: "a-d"}}})
	if r, _ = st.PlanReset(shared, p, "a"); !slices.Equal(r.SharedWith, []string{"z"}) || r.Shared != ServiceVolumeName(p, "a-d") {
		t.Errorf("compartido declarado = %+v", r)
	}
	st.Containers[2].Volumes = []string{ServiceVolumeName(p, "a-d")}
	if r, _ = st.PlanReset(set, p, "a"); !slices.Equal(r.SharedWith, []string{"c"}) {
		t.Errorf("compartido en marcha = %+v", r)
	}

	st.Volumes[1].Labels[LabelServiceRoot] = "otra"
	st.Containers[0].Labels = nil
	if f := st.Foreign(); len(f) != 2 {
		t.Errorf("de otra raíz = %v", f)
	}
}
