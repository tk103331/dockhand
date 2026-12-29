package docker

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

func TestPortSpecPortBinding(t *testing.T) {
	tests := []struct {
		name     string
		spec     PortSpec
		wantPort string
		wantHost string
		wantErr  string
	}{
		{name: "default tcp", spec: PortSpec{HostPort: 8080, ContainerPort: 80}, wantPort: "80/tcp", wantHost: "8080"},
		{name: "uppercase udp", spec: PortSpec{HostPort: 5353, ContainerPort: 53, Protocol: "UDP"}, wantPort: "53/udp", wantHost: "5353"},
		{name: "ephemeral host port", spec: PortSpec{ContainerPort: 80}, wantPort: "80/tcp", wantHost: ""},
		{name: "sctp", spec: PortSpec{HostPort: 9000, ContainerPort: 9000, Protocol: "sctp"}, wantPort: "9000/sctp", wantHost: "9000"},
		{name: "container port zero", spec: PortSpec{ContainerPort: 0}, wantErr: "container port 0"},
		{name: "container port too large", spec: PortSpec{ContainerPort: 70000}, wantErr: "container port 70000"},
		{name: "negative host port", spec: PortSpec{HostPort: -1, ContainerPort: 80}, wantErr: "host port -1"},
		{name: "host port too large", spec: PortSpec{HostPort: 70000, ContainerPort: 80}, wantErr: "host port 70000"},
		{name: "unknown protocol", spec: PortSpec{ContainerPort: 80, Protocol: "http"}, wantErr: `unknown protocol "http"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port, binding, err := tc.spec.PortBinding()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("PortBinding() err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("PortBinding(): %v", err)
			}
			if got := port.String(); got != tc.wantPort {
				t.Errorf("port = %q, want %q", got, tc.wantPort)
			}
			if binding.HostPort != tc.wantHost {
				t.Errorf("HostPort = %q, want %q", binding.HostPort, tc.wantHost)
			}
		})
	}
}

func TestParseRestartPolicy(t *testing.T) {
	policy, err := parseRestartPolicy("")
	if err != nil || policy.Name != "" {
		t.Fatalf("empty policy = %+v, %v", policy, err)
	}
	policy, err = parseRestartPolicy("always")
	if err != nil || policy.Name != container.RestartPolicyAlways {
		t.Fatalf("always = %+v, %v", policy, err)
	}
	policy, err = parseRestartPolicy("on-failure:3")
	if err != nil || policy.Name != container.RestartPolicyOnFailure || policy.MaximumRetryCount != 3 {
		t.Fatalf("on-failure:3 = %+v, %v", policy, err)
	}
	for _, bad := range []string{"sometimes", "always:2", "on-failure:x", "on-failure:-1"} {
		if _, err := parseRestartPolicy(bad); err == nil {
			t.Errorf("parseRestartPolicy(%q) succeeded, want error", bad)
		}
	}
}

func TestContainerCreateBuildsConfigAndHostConfig(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	res, err := c.ContainerCreate(context.Background(), ContainerSpec{
		Image:      "nginx:latest",
		Name:       "web",
		Command:    []string{"nginx", "-g", "daemon off;"},
		Env:        []string{"A=B", "C=D"},
		WorkingDir: "/app",
		Ports: []PortSpec{
			{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"},
			{ContainerPort: 53, Protocol: "udp"},
		},
		RestartPolicy: "unless-stopped",
	})
	if err != nil {
		t.Fatalf("ContainerCreate: %v", err)
	}
	if res.ID != "newcontainerid" {
		t.Fatalf("ContainerCreate id = %q", res.ID)
	}
	if res.StartErr != nil {
		t.Fatalf("StartErr = %v, want nil", res.StartErr)
	}
	if !d.hasRequest("POST /v1.56/containers/create", "name=web") {
		t.Fatalf("create request missing name=web; requests: %v", d.full)
	}

	var req container.CreateRequest
	if err := json.Unmarshal(d.body(), &req); err != nil {
		t.Fatalf("decode create body: %v (%s)", err, d.body())
	}
	if req.Config == nil || req.HostConfig == nil {
		t.Fatalf("create body missing config: %s", d.body())
	}
	if req.Config.Image != "nginx:latest" || req.Config.WorkingDir != "/app" {
		t.Errorf("Config image/workdir = %q %q", req.Config.Image, req.Config.WorkingDir)
	}
	if !reflect.DeepEqual(req.Config.Cmd, []string{"nginx", "-g", "daemon off;"}) {
		t.Errorf("Config.Cmd = %v", req.Config.Cmd)
	}
	if !reflect.DeepEqual(req.Config.Env, []string{"A=B", "C=D"}) {
		t.Errorf("Config.Env = %v", req.Config.Env)
	}

	port80 := network.MustParsePort("80/tcp")
	port53 := network.MustParsePort("53/udp")
	if _, ok := req.Config.ExposedPorts[port80]; !ok {
		t.Errorf("ExposedPorts missing 80/tcp: %v", req.Config.ExposedPorts)
	}
	if _, ok := req.Config.ExposedPorts[port53]; !ok {
		t.Errorf("ExposedPorts missing 53/udp: %v", req.Config.ExposedPorts)
	}
	if got := req.HostConfig.PortBindings[port80]; len(got) != 1 || got[0].HostPort != "8080" {
		t.Errorf("PortBindings[80/tcp] = %+v", got)
	}
	if got := req.HostConfig.PortBindings[port53]; len(got) != 1 || got[0].HostPort != "" {
		t.Errorf("PortBindings[53/udp] = %+v, want empty ephemeral host port", got)
	}
	if req.HostConfig.PublishAllPorts {
		t.Error("PublishAllPorts = true, want false")
	}
	if req.HostConfig.RestartPolicy.Name != container.RestartPolicyUnlessStopped {
		t.Errorf("RestartPolicy = %+v", req.HostConfig.RestartPolicy)
	}
	if !d.hasRequest("POST /v1.56/containers/create", "") {
		t.Errorf("missing create request; requests: %v", d.seen())
	}
}

func TestContainerCreateAutoStart(t *testing.T) {
	t.Run("starts the container", func(t *testing.T) {
		c, d := newFakeClient(t, "1.56")
		res, err := c.ContainerCreate(context.Background(), ContainerSpec{
			Image:     "nginx:latest",
			Name:      "autostart",
			AutoStart: true,
		})
		if err != nil {
			t.Fatalf("ContainerCreate: %v", err)
		}
		if res.ID != "newcontainerid" {
			t.Fatalf("id = %q", res.ID)
		}
		if res.StartErr != nil {
			t.Fatalf("StartErr = %v, want nil", res.StartErr)
		}
		if !d.hasRequest("POST /v1.56/containers/newcontainerid/start", "") {
			t.Errorf("auto-start request missing; requests: %v", d.seen())
		}
	})

	t.Run("start failure keeps ID and reports a distinct start error", func(t *testing.T) {
		c, _ := newFakeClient(t, "1.56")
		res, err := c.ContainerCreate(context.Background(), ContainerSpec{
			Image:     "nginx:latest",
			Name:      "startfail",
			AutoStart: true,
		})
		if err != nil {
			t.Fatalf("ContainerCreate returned a create error on start failure: %v", err)
		}
		if res.ID != "c2" {
			t.Fatalf("ID = %q, want c2", res.ID)
		}
		de, ok := AsError(res.StartErr)
		if !ok || de.Op != "Start" || de.Kind != KindConflict {
			t.Fatalf("StartErr = %#v, want a distinct Start conflict", res.StartErr)
		}
	})
}

func TestContainerCreateValidationAndDaemonErrors(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	ctx := context.Background()

	cases := []ContainerSpec{
		{Image: "  "},
		{Image: "nginx:latest", Ports: []PortSpec{{ContainerPort: 0}}},
		{Image: "nginx:latest", RestartPolicy: "sometimes"},
	}
	for i, spec := range cases {
		_, err := c.ContainerCreate(ctx, spec)
		de, ok := AsError(err)
		if !ok || de.Op != "ContainerCreate" || de.Kind != KindInvalid {
			t.Fatalf("case %d: ContainerCreate(%+v) = %#v, want invalid", i, spec, err)
		}
	}
	if d.hasRequest("POST /v1.56/containers/create", "") {
		t.Fatal("invalid specs were sent to the daemon")
	}

	_, err := c.ContainerCreate(ctx, ContainerSpec{Image: "nginx:latest", Name: "taken"})
	de, ok := AsError(err)
	if !ok || de.Op != "ContainerCreate" || de.Kind != KindConflict ||
		!strings.Contains(de.Message, "already in use") {
		t.Fatalf("ContainerCreate(taken) = %#v, want conflict", err)
	}
}
