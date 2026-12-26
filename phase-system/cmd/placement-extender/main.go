package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
	"github.com/SNU-RTOS/RTACC/internal/placementextender"
)

func main() {
	listen := flag.String("listen", ":9444", "HTTP listen address")
	cpuText := flag.String("candidate-cpus", "2-19", "candidate logical CPUs")
	leaseNamespace := flag.String("lease-namespace", "kube-system", "namespace for placement Leases")
	flag.Parse()
	cpus, err := parseCPUSet(*cpuText)
	if err != nil {
		log.Fatal(err)
	}
	config, err := rest.InClusterConfig()
	if err != nil {
		log.Fatal(err)
	}
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(rtaccv1alpha1.AddToScheme(scheme))
	c, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		log.Fatal(err)
	}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		log.Fatal(err)
	}
	server := &placementextender.Server{Client: c, Clientset: clientset, CandidateCPUs: cpus, LeaseNamespace: *leaseNamespace, Holder: placementextender.DefaultHolder()}
	log.Printf("placement extender listening on %s with CPUs %v", *listen, cpus)
	log.Fatal(http.ListenAndServe(*listen, server.Handler()))
}

func parseCPUSet(value string) ([]int, error) {
	seen := map[int]bool{}
	result := []int{}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		bounds := strings.Split(part, "-")
		if len(bounds) > 2 {
			return nil, fmt.Errorf("invalid CPU set %q", value)
		}
		first, err := strconv.Atoi(bounds[0])
		if err != nil || first < 0 {
			return nil, fmt.Errorf("invalid CPU %q", part)
		}
		last := first
		if len(bounds) == 2 {
			last, err = strconv.Atoi(bounds[1])
			if err != nil || last < first {
				return nil, fmt.Errorf("invalid CPU range %q", part)
			}
		}
		for cpu := first; cpu <= last; cpu++ {
			if seen[cpu] {
				return nil, fmt.Errorf("duplicate CPU %d", cpu)
			}
			seen[cpu] = true
			result = append(result, cpu)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("empty CPU set")
	}
	return result, nil
}
