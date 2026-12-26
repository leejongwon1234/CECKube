package main

import (
	"context"
	"testing"

	"github.com/containerd/nri/pkg/api"
)

func TestManagedPodFailsClosedWithoutPlacement(t *testing.T) {
	p := &CoreBindingPlugin{}
	pod := &api.PodSandbox{Id: "p", Labels: map[string]string{"rtacc.io/managed": "true"}}
	if _, _, err := p.CreateContainer(context.Background(), pod, &api.Container{Id: "c"}); err == nil {
		t.Fatal("expected managed Pod rejection")
	}
}

func TestManagedPodGetsCPUAndPriority(t *testing.T) {
	p := &CoreBindingPlugin{}
	pod := &api.PodSandbox{Id: "p", Labels: map[string]string{"rtacc.io/managed": "true"}, Annotations: map[string]string{"rtacc.io/core-id": "7", "rtacc.io/fifo-priority": "44"}}
	adjust, _, err := p.CreateContainer(context.Background(), pod, &api.Container{Id: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if adjust.Linux != nil {
		t.Fatalf("NRI must not configure container CPU resources: %#v", adjust.Linux)
	}
	env := map[string]string{}
	for _, entry := range adjust.Env {
		env[entry.Key] = entry.Value
	}
	if env["RTACC_FIFO_PRIORITY"] != "44" || env["RTACC_CPU_ID"] != "7" {
		t.Fatalf("scheduling environment mismatch: %#v", adjust.Env)
	}
}

func TestRejectsInvalidSchedulingMetadata(t *testing.T) {
	for _, ann := range []map[string]string{
		{"rtacc.io/core-id": "2-3", "rtacc.io/fifo-priority": "44"},
		{"rtacc.io/core-id": "-1", "rtacc.io/fifo-priority": "44"},
		{"rtacc.io/core-id": "9999999999999999999999999", "rtacc.io/fifo-priority": "44"},
		{"rtacc.io/core-id": "2"},
		{"rtacc.io/core-id": "2", "rtacc.io/fifo-priority": "99"},
	} {
		pod := &api.PodSandbox{Id: "p", Labels: map[string]string{"rtacc.io/managed": "true"}, Annotations: ann}
		if _, _, err := (&CoreBindingPlugin{}).CreateContainer(context.Background(), pod, &api.Container{}); err == nil {
			t.Fatalf("expected rejection for %#v", ann)
		}
	}
}

func TestLegacyAndUnrelatedContainers(t *testing.T) {
	p := &CoreBindingPlugin{}
	for _, priority := range []string{"", "37"} {
		pod := &api.PodSandbox{Id: "p", Annotations: map[string]string{"core-id": "3"}}
		container := &api.Container{}
		want := "99"
		if priority != "" {
			container.Env = []string{"RTACC_FIFO_PRIORITY=" + priority}
			want = priority
		}
		a, _, err := p.CreateContainer(context.Background(), pod, container)
		if err != nil || a.Linux != nil {
			t.Fatalf("legacy adjustment: %v %#v", err, a)
		}
		env := map[string]string{}
		for _, e := range a.Env {
			env[e.Key] = e.Value
		}
		if env["RTACC_CPU_ID"] != "3" || env["RTACC_FIFO_PRIORITY"] != want {
			t.Fatal(env)
		}
	}
	if a, _, err := p.CreateContainer(context.Background(), &api.PodSandbox{}, &api.Container{}); err != nil || a != nil {
		t.Fatalf("unrelated container adjusted: %v %#v", err, a)
	}
}
