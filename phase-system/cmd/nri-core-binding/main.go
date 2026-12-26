package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"
)

type CoreBindingPlugin struct{}

func (p *CoreBindingPlugin) Configure(ctx context.Context, config, runtime, version string) (stub.EventMask, error) {
	log.Printf("CoreBindingPlugin configured: config=%s, runtime=%s, version=%s", config, runtime, version)
	// Returning 0 here is fine; the stub discovers handlers automatically.
	return 0, nil
}

func (p *CoreBindingPlugin) Synchronize(ctx context.Context, pods []*api.PodSandbox, containers []*api.Container) ([]*api.ContainerUpdate, error) {
	log.Printf("Synchronizing %d pods and %d containers", len(pods), len(containers))
	return nil, nil
}

func (p *CoreBindingPlugin) RunPodSandbox(ctx context.Context, pod *api.PodSandbox) error {
	log.Printf("Running pod sandbox: %s", pod.Id)
	return nil
}

func (p *CoreBindingPlugin) StopPodSandbox(ctx context.Context, pod *api.PodSandbox) error {
	log.Printf("Stopping pod sandbox: %s", pod.Id)
	return nil
}

func (p *CoreBindingPlugin) RemovePodSandbox(ctx context.Context, pod *api.PodSandbox) error {
	log.Printf("Removing pod sandbox: %s", pod.Id)
	return nil
}

func (p *CoreBindingPlugin) CreateContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	log.Printf("Creating container: %s in pod %s", container.Id, pod.Id)

	// Read desired core binding from pod annotations.
	cpus := getCPUSetFromAnnotations(pod.Annotations)
	managed := pod.GetLabels()["rtacc.io/managed"] == "true"
	if cpus == "" {
		if managed {
			return nil, nil, fmt.Errorf("managed RT task %s is missing a valid rtacc.io/core-id annotation", pod.Id)
		}
		log.Printf("No core-id/cpuset annotation found for pod %s", pod.Id)
		return nil, nil, nil
	}
	if !isDigits(cpus) {
		return nil, nil, fmt.Errorf("RT task %s requires exactly one logical CPU, got %q", pod.Id, cpus)
	}
	cpu, err := strconv.Atoi(cpus)
	if err != nil || cpu < 0 {
		return nil, nil, fmt.Errorf("RT task %s has invalid CPU %q", pod.Id, cpus)
	}
	priority := ""
	if pod.Annotations != nil {
		priority = strings.TrimSpace(pod.Annotations["rtacc.io/fifo-priority"])
	}
	if managed {
		parsed, err := strconv.Atoi(priority)
		if err != nil || parsed < 8 || parsed > 80 {
			return nil, nil, fmt.Errorf("managed RT task %s has invalid rtacc.io/fifo-priority %q", pod.Id, priority)
		}
	} else {
		// Static benchmark manifests use priority 99 unless explicitly supplied.
		if priority == "" {
			for _, entry := range container.Env {
				if strings.HasPrefix(entry, "RTACC_FIFO_PRIORITY=") {
					priority = strings.TrimPrefix(entry, "RTACC_FIFO_PRIORITY=")
					break
				}
			}
		}
		if priority == "" {
			priority = "99"
		}
		parsed, err := strconv.Atoi(priority)
		if err != nil || parsed < 1 || parsed > 99 {
			return nil, nil, fmt.Errorf("RT task %s has invalid FIFO priority %q", pod.Id, priority)
		}
	}

	// Task-owned scheduling setup: never narrow the container cpuset here.
	adjust := &api.ContainerAdjustment{}
	adjust.AddEnv("RTACC_CPU_ID", strconv.Itoa(cpu))
	adjust.AddEnv("RTACC_FIFO_PRIORITY", priority)

	log.Printf("Injecting task scheduling environment for container %s: CPU=%d priority=%s", container.Id, cpu, priority)
	return adjust, nil, nil
}

func (p *CoreBindingPlugin) PostCreateContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Post-creating container: %s", container.Id)
	return nil
}

func (p *CoreBindingPlugin) StartContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Starting container: %s", container.Id)
	return nil
}

func (p *CoreBindingPlugin) PostStartContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Post-starting container: %s", container.Id)
	return nil
}

func (p *CoreBindingPlugin) UpdateContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container, resources *api.LinuxResources) ([]*api.ContainerUpdate, error) {
	log.Printf("Updating container: %s", container.Id)
	return nil, nil
}

func (p *CoreBindingPlugin) PostUpdateContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Post-updating container: %s", container.Id)
	return nil
}

func (p *CoreBindingPlugin) StopContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Stopping container: %s", container.Id)
	return nil
}

func (p *CoreBindingPlugin) RemoveContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) error {
	log.Printf("Removing container: %s", container.Id)
	return nil
}

// getCPUSetFromAnnotations extracts a cpuset string from known annotation keys.
// Accepts either a single core id (e.g., "3") or a cpuset list/range (e.g., "1,3-5").
func getCPUSetFromAnnotations(ann map[string]string) string {
	if ann == nil {
		return ""
	}
	keys := []string{
		"rtacc.io/core-id",
		"scheduling.waters2019.io/core-id",
		"core-id",
		"cpuset.cpus",
	}
	var raw string
	for _, k := range keys {
		if v, ok := ann[k]; ok {
			raw = strings.TrimSpace(v)
			if raw != "" {
				break
			}
		}
	}

	if raw == "" {
		return ""
	}
	// If strictly digits, normalize to that single CPU.
	if isDigits(raw) {
		return raw
	}
	// Allow only digits, comma, hyphen.
	for _, ch := range raw {
		if !(ch >= '0' && ch <= '9') && ch != ',' && ch != '-' {
			return ""
		}
	}
	// Basic cleanup: collapse spaces.
	raw = strings.ReplaceAll(raw, " ", "")
	return raw
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func main() {
	p := &CoreBindingPlugin{}
	s, err := stub.New(p)
	if err != nil {
		log.Fatalf("Failed to create NRI plugin stub: %v", err)
	}
	if err := s.Run(context.Background()); err != nil {
		log.Printf("Plugin exited (%v)", err)
		os.Exit(1)
	}
}
