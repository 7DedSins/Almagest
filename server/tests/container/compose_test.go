//go:build container

package container

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// composePort is one published port, for example {"5200", 8080, "127.0.0.1"}. An empty HostIP means every address.
type composePort struct {
	Published string
	Target    int
	HostIP    string `json:"host_ip"`
}

// composeMount is one volume or folder, for example {"volume", "almagest-data", "/data", false}.
type composeMount struct {
	Type, Source, Target string
	ReadOnly             bool `json:"read_only"`
}

// composeConfig is the part of "docker compose config" that the tests read. Other fields are ignored.
type composeConfig struct {
	Name    string
	Volumes map[string]struct {
		Name     string
		External bool
	}
	Services map[string]struct {
		ContainerName string `json:"container_name"`
		Privileged    bool
		NetworkMode   string `json:"network_mode"`
		Pid, Ipc      string
		CapAdd        []string `json:"cap_add"`
		Devices       []json.RawMessage
		Ports         []composePort
		Volumes       []composeMount
	}
}

// composeArgs puts --project-name almagest-test-... and both file paths before the command.
func composeArgs(project, file, override string) []string {
	return []string{"compose", "--project-name", project, "--file", file, "--file", override}
}

// dockerJSON runs a command and reads its JSON answer into a T. dockerJSON[composeConfig] returns a composeConfig.
func dockerJSON[T any](t *testing.T, args ...string) T {
	t.Helper()

	output := docker(t, t.Context(), args...)
	var value T

	if err := json.Unmarshal([]byte(output), &value); err != nil {
		t.Fatalf("read Docker JSON: %v\n%s", err, output)
	}

	return value
}

// TestComposeKeepsData starts the quick file, then the strict file on the same data, as a person would do.
// Only the first start may apply migrations. It never touches a real Almagest on this computer.
func TestComposeKeepsData(t *testing.T) {
	volume := createVolume(t)
	override := filepath.Join(t.TempDir(), "override.yaml")
	// 127.0.0.1::8080 lets Docker pick the host port. The external volume already exists.
	yaml := fmt.Sprintf("services:\n  almagest:\n    build: !reset null\n    image: %q\n"+
		"    ports: !override [\"127.0.0.1::8080\"]\n"+
		"volumes:\n  almagest-data:\n    name: %q\n    external: true\n", *image, volume)

	if err := os.WriteFile(override, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}

	files := [][]string{
		composeArgs(volume, composePath(t, "compose.yaml"), override),
		composeArgs(volume, composePath(t, "compose.hardened.yaml"), override),
	}

	// Nothing has started yet. A wrong volume name here would be the owner's real data, so check first.
	for _, args := range files {
		config := dockerJSON[composeConfig](t, append(args, "config", "--format", "json")...)
		service := config.Services["almagest"]
		data := config.Volumes["almagest-data"]

		if !strings.HasPrefix(config.Name, "almagest-test-") || config.Name != volume ||
			len(config.Volumes) != 1 || data.Name != volume || !data.External ||
			len(config.Services) != 1 || service.ContainerName != "" ||
			// Published is "" when Docker may choose the port. Another Compose version may write "0".
			(!slices.Equal(service.Ports, []composePort{{"", 8080, "127.0.0.1"}}) &&
				!slices.Equal(service.Ports, []composePort{{"0", 8080, "127.0.0.1"}})) {
			t.Fatalf("unsafe Compose config for %v: %+v", args, config)
		}
	}

	// The almagest-test-... project goes down before the override file and volume are removed.
	t.Cleanup(func() {
		args := files[1]

		if t.Failed() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, "docker", append(args, "logs")...).CombinedOutput()
			t.Logf("Compose logs (error %v):\n%s", err, output)
		}

		cleanupDocker(t, append(args, "down", "--timeout", "10")...)
	})

	// previous is "" for the first container. After that it is the ID of the container that was replaced.
	var previous string

	for _, args := range files {
		docker(t, t.Context(), append(args, "up", "--detach", "--no-build", "--pull", "never")...)
		// "ps --quiet" prints only the container ID, 64 letters and digits.
		id := docker(t, t.Context(), append(args, "ps", "--quiet", "almagest")...)

		if id == "" || strings.ContainsAny(id, " \t\r\n") || id == previous {
			t.Fatalf("container ID = %q, want one new ID (previous %q)", id, previous)
		}

		checkHTTP(t, healthyURL(t, id))
		checkDatabase(t, id, 1, previous == "")
		previous = id
	}

	checkHardenedContainer(t, previous)
}

// composePath returns the full path to a file such as compose.yaml at the repository root.
func composePath(t *testing.T, file string) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join("..", "..", "..", file))

	if err != nil {
		t.Fatal(err)
	}

	return path
}

// checkHardenedContainer checks what Docker applied, including 512 MiB and a read-only root filesystem.
func checkHardenedContainer(t *testing.T, id string) {
	t.Helper()

	info := dockerJSON[struct {
		Config     struct{ User string }
		HostConfig struct {
			ReadonlyRootfs, Privileged   bool
			CapDrop, CapAdd, SecurityOpt []string
			Memory, NanoCpus, PidsLimit  int64
			Tmpfs                        map[string]string
			LogConfig                    struct{ Config map[string]string }
			RestartPolicy                struct{ Name string }
		}
	}](t, "inspect", "--format", "{{json .}}", id)

	// host holds what Docker really applied, not what the file asked for.
	host := info.HostConfig

	// any holds a string, a number or a bool. != compares the type too, so Memory needs int64 here.
	for _, check := range []struct {
		name      string
		got, want any
	}{
		{"Config.User", info.Config.User, "65532:65532"},
		{"ReadonlyRootfs", host.ReadonlyRootfs, true},
		{"CapDrop", fmt.Sprintf("%q", host.CapDrop), `["ALL"]`},
		{"CapAdd", fmt.Sprintf("%q", host.CapAdd), "[]"},
		{"Memory", host.Memory, int64(536870912)},
		{"NanoCpus", host.NanoCpus, int64(1500000000)},
		{"PidsLimit", host.PidsLimit, int64(128)},
		{"Privileged", host.Privileged, false},
		{"LogConfig.Config.max-size", host.LogConfig.Config["max-size"], "10m"},
		{"LogConfig.Config.max-file", host.LogConfig.Config["max-file"], "3"},
		{"RestartPolicy.Name", host.RestartPolicy.Name, "unless-stopped"},
	} {
		if check.got != check.want {
			t.Errorf("%s = %v, want %v", check.name, check.got, check.want)
		}
	}

	if !slices.Contains(host.SecurityOpt, "no-new-privileges:true") {
		t.Errorf("SecurityOpt = %q, want no-new-privileges:true", host.SecurityOpt)
	}

	for _, option := range []string{"size=64m", "nosuid", "nodev"} {
		if !slices.Contains(strings.Split(host.Tmpfs["/tmp"], ","), option) {
			t.Errorf("Tmpfs[/tmp] = %q, want option %q", host.Tmpfs["/tmp"], option)
		}
	}
}

// TestComposeFiles only reads the files. Both must use port 5200 and the same data, and nothing else may be writable.
func TestComposeFiles(t *testing.T) {
	for _, row := range []struct{ file, hostIP string }{
		{"compose.yaml", ""}, {"compose.hardened.yaml", "127.0.0.1"},
	} {
		t.Run(row.file, func(t *testing.T) {
			base := []string{"compose", "--file", composePath(t, row.file)}
			config := dockerJSON[composeConfig](t, append(base, "config", "--format", "json")...)
			service, ok := config.Services["almagest"]

			if config.Name != "almagest" || config.Volumes["almagest-data"].Name != "almagest-data" ||
				!ok || len(config.Services) != 1 {
				t.Errorf("project = %q, volumes = %v, services = %v, want almagest with volume almagest-data",
					config.Name, config.Volumes, config.Services)
			}

			port := composePort{"5200", 8080, row.hostIP}
			var writable []composeMount

			if !slices.Equal(service.Ports, []composePort{port}) {
				t.Errorf("ports = %+v, want [%+v]", service.Ports, port)
			}

			for _, mount := range service.Volumes {
				if strings.Contains(mount.Source, "docker.sock") {
					t.Errorf("mount source = %q, want a source without docker.sock", mount.Source)
				}

				if !mount.ReadOnly {
					writable = append(writable, mount)
				}
			}

			data := composeMount{"volume", "almagest-data", "/data", false}

			if !slices.Equal(writable, []composeMount{data}) {
				t.Errorf("writable mounts = %+v, want [%+v]", writable, data)
			}

			if service.Privileged || service.NetworkMode != "" || service.Pid != "" || service.Ipc != "" ||
				len(service.CapAdd) != 0 || len(service.Devices) != 0 {
				t.Errorf("privileged = %t, network_mode = %q, pid = %q, ipc = %q, cap_add = %v, devices = %v; want defaults",
					service.Privileged, service.NetworkMode, service.Pid, service.Ipc, service.CapAdd, service.Devices)
			}
		})
	}
}
