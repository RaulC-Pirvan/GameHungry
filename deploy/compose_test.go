// Package deploy has no code: its tests guard docker-compose.yml, so "go test ./..." (and CI)
// fails if a change exposes a service to the network or puts the admin next to CI containers,
// and Grafana's provisioning (grafana_test.go), so a dashboard never points at a missing datasource.
package deploy

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type composeFile struct {
	Services map[string]struct {
		Ports    []yaml.Node `yaml:"ports"`
		Networks yaml.Node   `yaml:"networks"` // a list or a map
		Volumes  []yaml.Node `yaml:"volumes"`  // "src:dst[:mode]" or long syntax
	} `yaml:"services"`
}

func loadCompose(t *testing.T) composeFile {
	t.Helper()
	data, err := os.ReadFile("docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var c composeFile
	if err := yaml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Services) == 0 {
		t.Fatal("no services parsed")
	}
	return c
}

// networks returns a service's networks; none listed means compose's "default".
func networks(n yaml.Node) []string {
	var out []string
	switch n.Kind {
	case yaml.SequenceNode:
		for _, item := range n.Content {
			out = append(out, item.Value)
		}
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			out = append(out, n.Content[i].Value)
		}
	default:
		out = []string{"default"}
	}
	return out
}

// TestPortsLoopbackOnly: every published port is bound to 127.0.0.1 on the host. Without the
// address Docker publishes on every interface, the LAN included.
func TestPortsLoopbackOnly(t *testing.T) {
	for name, svc := range loadCompose(t).Services {
		for _, p := range svc.Ports {
			switch p.Kind {
			case yaml.ScalarNode: // "127.0.0.1:8080:8080"
				if !strings.HasPrefix(p.Value, "127.0.0.1:") {
					t.Errorf("%s: port %q is not bound to 127.0.0.1", name, p.Value)
				}
			case yaml.MappingNode: // long syntax: host_ip must be set
				var long struct {
					HostIP string `yaml:"host_ip"`
				}
				if err := p.Decode(&long); err != nil || long.HostIP != "127.0.0.1" {
					t.Errorf("%s: long-syntax port without host_ip: 127.0.0.1", name)
				}
			}
		}
	}
}

// TestAdminIsolatedFromCI: the app (preview + admin) shares a network only with Floci (media)
// and Prometheus (metrics), never with Jenkins, docker:dind or anything else, since CI build
// containers run pull request code.
func TestAdminIsolatedFromCI(t *testing.T) {
	c := loadCompose(t)
	if got := networks(c.Services["app"].Networks); !slices.Equal(got, []string{"admin"}) {
		t.Errorf("app networks = %v, want [admin]", got)
	}
	for name, svc := range c.Services {
		allowed := name == "app" || name == "floci" || name == "prometheus"
		if !allowed && slices.Contains(networks(svc.Networks), "admin") {
			t.Errorf("%s is on the admin network", name)
		}
	}
}

// TestDockerSocketOnlyBehindProxy: the Docker socket is root on the Docker host, even mounted
// read-only, so only docker-proxy (which allows GET on containers, info and version) mounts
// it, and only cAdvisor and Alloy share its network.
func TestDockerSocketOnlyBehindProxy(t *testing.T) {
	c := loadCompose(t)
	for name, svc := range c.Services {
		for _, v := range svc.Volumes {
			src := v.Value
			if v.Kind == yaml.MappingNode {
				var long struct {
					Source string `yaml:"source"`
				}
				_ = v.Decode(&long)
				src = long.Source
			}
			if strings.Contains(src, "docker.sock") && name != "docker-proxy" {
				t.Errorf("%s mounts the Docker socket (%s): go through docker-proxy", name, src)
			}
		}
		if !slices.Contains([]string{"docker-proxy", "cadvisor", "alloy"}, name) && slices.Contains(networks(svc.Networks), "docker-api") {
			t.Errorf("%s is on the docker-api network", name)
		}
	}
}
