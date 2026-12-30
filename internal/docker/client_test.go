package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
)

// fakeDaemon is a minimal Docker Engine API over httptest. apiVersion is what
// it reports on /_ping; every other route must arrive under /v<apiVersion>.
type fakeDaemon struct {
	apiVersion string
	mu         sync.Mutex
	requests   []string      // "METHOD /path" for API version checks
	full       []string      // "METHOD /path?query" for query checks
	slow       chan struct{} // when non-nil, /containers/json blocks until closed or the request is canceled
	lastBody   []byte        // last body captured by a handler that called saveBody

	execSlowStarted chan struct{}
	execSlowClosed  chan struct{}
	eventsClosed    chan struct{}
	execRunningSeen bool
	execStuckSeen   int          // creates recorded for a session that never exits
	execStuckDone   bool         // when set, the stuck exec reports its real exit
	execCreateReqs  []execCreate // every POST /containers/{id}/exec body
}

// execCreate is one exec creation the daemon accepted, for tests that must
// tell the session's own exec from a cleanup request.
type execCreate struct {
	container string
	body      []byte
}

func (d *fakeDaemon) execCreates() []execCreate {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]execCreate(nil), d.execCreateReqs...)
}

func (d *fakeDaemon) saveExecCreate(r *http.Request, container string) {
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	d.mu.Lock()
	d.lastBody = b
	d.execCreateReqs = append(d.execCreateReqs, execCreate{container: container, body: append([]byte(nil), b...)})
	d.mu.Unlock()
}

func (d *fakeDaemon) saveBody(r *http.Request) {
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	d.mu.Lock()
	d.lastBody = b
	d.mu.Unlock()
}

func (d *fakeDaemon) body() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.lastBody...)
}

// hijackExec answers an exec attach with a 101 upgrade and the canned stream:
// multiplexed stdout/stderr frames for a non-TTY exec, raw text for a TTY exec.
func (d *fakeDaemon) hijackExec(w http.ResponseWriter, tty bool) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "hijacking not supported")
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	contentType := "application/vnd.docker.multiplexed-stream"
	if tty {
		contentType = "application/vnd.docker.raw-stream"
	}
	_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: " + contentType + "\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	if tty {
		_, _ = rw.WriteString("tty output\n")
	} else {
		_, _ = rw.Write(multiplexFrame(stdcopy.Stdout, "hi\n"))
		_, _ = rw.Write(multiplexFrame(stdcopy.Stderr, "oops\n"))
	}
	_ = rw.Flush()
}

// hijackExecSlow upgrades, sends one frame, then holds the connection open
// until the client closes it (or a test-safety deadline expires).
func (d *fakeDaemon) hijackExecSlow(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "hijacking not supported")
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	defer func() {
		if d.execSlowClosed != nil {
			close(d.execSlowClosed)
		}
	}()
	_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	_, _ = rw.Write(multiplexFrame(stdcopy.Stdout, "partial\n"))
	_ = rw.Flush()
	if d.execSlowStarted != nil {
		close(d.execSlowStarted)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.Copy(io.Discard, conn)
}

// hijackExecBig upgrades and streams more multiplexed output than
// maxExecOutput so the client's output cap is exercised.
func (d *fakeDaemon) hijackExecBig(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "hijacking not supported")
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	_, _ = rw.Write(multiplexFrame(stdcopy.Stdout, strings.Repeat("x", 128*1024)))
	_ = rw.Flush()
}

func (d *fakeDaemon) record(r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests = append(d.requests, r.Method+" "+r.URL.Path)
	d.full = append(d.full, r.Method+" "+r.URL.RequestURI())
}

func (d *fakeDaemon) seen() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.requests...)
}

// hasRequest reports whether any request matched method+URI has the given
// substring in its query string.
func (d *fakeDaemon) hasRequest(methodAndPath, queryPart string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, req := range d.full {
		path, query, _ := strings.Cut(req, "?")
		if path == methodAndPath && strings.Contains(query, queryPart) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func writeErr(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, `{"message":`+quote(message)+`}`)
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func (d *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.record(r)
	p := r.URL.Path
	prefix := "/v" + d.apiVersion
	if p == "/_ping" || p == prefix+"/_ping" {
		w.Header().Set("Api-Version", d.apiVersion)
		w.Header().Set("Ostype", "linux")
		w.Header().Set("Docker-Experimental", "true")
		w.Header().Set("Builder-Version", "2")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "OK")
		}
		return
	}
	if !strings.HasPrefix(p, prefix+"/") {
		writeErr(w, http.StatusNotFound, "page not found: "+p)
		return
	}
	route := strings.TrimPrefix(p, prefix)
	switch {
	case route == "/containers/json" && r.Method == http.MethodGet:
		if d.slow != nil {
			select {
			case <-d.slow:
			case <-r.Context().Done():
				return
			}
		}
		if r.URL.Query().Get("all") == "1" {
			writeJSON(w, http.StatusOK, `[
				{"Id":"c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Names":["/web"],"Image":"nginx:latest","State":"running","Status":"Up 2 hours"},
				{"Id":"c2bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","Names":["/db"],"Image":"postgres:16","State":"exited","Status":"Exited (0) 1 hour ago"}
			]`)
			return
		}
		writeJSON(w, http.StatusOK, `[
			{"Id":"c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Names":["/web"],"Image":"nginx:latest","State":"running","Status":"Up 2 hours"}
		]`)
	case route == "/containers/c1/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"Id":"c1","Name":"/web","Image":"nginx:latest","State":{"Status":"running","Running":true}}`)
	case route == "/containers/missing/json" && r.Method == http.MethodGet:
		writeErr(w, http.StatusNotFound, "No such container: missing")
	case route == "/containers/boom/json" && r.Method == http.MethodGet:
		writeErr(w, http.StatusInternalServerError, "boom")
	case route == "/containers/c1/start" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	case route == "/containers/c2/start" && r.Method == http.MethodPost:
		writeErr(w, http.StatusConflict, "container c2 is already running")
	case route == "/containers/c1/stop" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	case route == "/containers/c1/restart" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	case route == "/containers/c1" && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case route == "/containers/c2" && r.Method == http.MethodDelete:
		writeErr(w, http.StatusConflict, "You cannot remove a running container c2")
	case route == "/containers/c1/logs" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		_, _ = io.WriteString(w, "line one\nline two\n")
	case route == "/images/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `[{"Id":"sha256:aaa","RepoTags":["nginx:latest"],"Size":142000000}]`)
	case route == "/volumes" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"Volumes":[{"Name":"pgdata","Driver":"local","Mountpoint":"/var/lib/docker/volumes/pgdata/_data"}],"Warnings":null}`)
	case route == "/networks" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `[{"Name":"bridge","Id":"net1","Driver":"bridge","Scope":"local"}]`)
	case route == "/info" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"daemon-1","Containers":5,"ContainersRunning":5,"OperatingSystem":"OrbStack","ServerVersion":"29.8.2"}`)
	case route == "/images/sha256:aaa" && r.Method == http.MethodDelete:
		writeJSON(w, http.StatusOK, `[{"Untagged":"nginx:latest"},{"Deleted":"sha256:aaa"}]`)
	case route == "/images/missing" && r.Method == http.MethodDelete:
		writeErr(w, http.StatusNotFound, "No such image: missing")
	case route == "/images/prune" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusOK, `{"ImagesDeleted":[{"Deleted":"sha256:old1"},{"Untagged":"old:latest"}],"SpaceReclaimed":2048}`)
	case route == "/volumes/pgdata" && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case route == "/volumes/used" && r.Method == http.MethodDelete:
		writeErr(w, http.StatusConflict, "volume is in use - [c1]")
	case strings.HasPrefix(route, "/containers/") && strings.HasSuffix(route, "/exec") && r.Method == http.MethodPost:
		id := strings.TrimSuffix(strings.TrimPrefix(route, "/containers/"), "/exec")
		d.saveExecCreate(r, id)
		switch id {
		case "c1":
			writeJSON(w, http.StatusCreated, `{"Id":"exec1"}`)
		case "ctty":
			writeJSON(w, http.StatusCreated, `{"Id":"exectty"}`)
		case "cslow":
			writeJSON(w, http.StatusCreated, `{"Id":"execslow"}`)
		case "cbig":
			writeJSON(w, http.StatusCreated, `{"Id":"execbig"}`)
		case "crunning":
			writeJSON(w, http.StatusCreated, `{"Id":"execrunning"}`)
		case "cempty":
			writeJSON(w, http.StatusCreated, `{"Id":"execempty"}`)
		case "cmismatch":
			writeJSON(w, http.StatusCreated, `{"Id":"execmismatch"}`)
		case "cstuck":
			// The session's exec never finishes; the cleanup exec does.
			d.mu.Lock()
			d.execStuckSeen++
			n := d.execStuckSeen
			d.mu.Unlock()
			if n == 1 {
				writeJSON(w, http.StatusCreated, `{"Id":"execstuck"}`)
			} else {
				writeJSON(w, http.StatusCreated, `{"Id":"execkill"}`)
			}
		case "missing":
			writeErr(w, http.StatusNotFound, "No such container: missing")
		default:
			writeErr(w, http.StatusNotFound, "No such container: "+id)
		}
	case route == "/exec/exec1/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, false)
	case route == "/exec/exectty/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, true)
	case route == "/exec/execslow/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExecSlow(w)
	case route == "/exec/execbig/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExecBig(w)
	case route == "/exec/execrunning/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, false)
	case route == "/exec/execempty/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, false)
	case route == "/exec/execmismatch/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, false)
	case route == "/exec/execstuck/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, true)
	case route == "/exec/execkill/start" && r.Method == http.MethodPost:
		_, _ = io.Copy(io.Discard, r.Body)
		d.hijackExec(w, false)
	case route == "/exec/exec1/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"exec1","Running":false,"ExitCode":7,"Pid":42}`)
	case route == "/exec/exectty/resize" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusOK)
	case route == "/exec/execslow/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"execslow","Running":false,"ExitCode":0}`)
	case route == "/exec/exectty/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"exectty","Running":false,"ExitCode":0,"Pid":43}`)
	case route == "/exec/execbig/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"execbig","Running":false,"ExitCode":0,"Pid":44}`)
	case route == "/exec/execrunning/json" && r.Method == http.MethodGet:
		// First inspection still reports Running with the default exit code 0;
		// the second reports the real result. This exercises the wait loop.
		d.mu.Lock()
		first := !d.execRunningSeen
		d.execRunningSeen = true
		d.mu.Unlock()
		if first {
			writeJSON(w, http.StatusOK, `{"ID":"execrunning","Running":true,"ExitCode":0,"Pid":45}`)
		} else {
			writeJSON(w, http.StatusOK, `{"ID":"execrunning","Running":false,"ExitCode":5,"Pid":45}`)
		}
	case route == "/exec/execempty/json" && r.Method == http.MethodGet:
		// The daemon reports completion but no exec identity: Exec must reject
		// this rather than returning a false success with exit code 0.
		writeJSON(w, http.StatusOK, `{"Running":false,"ExitCode":0}`)
	case route == "/exec/execmismatch/json" && r.Method == http.MethodGet:
		// The daemon inspected a different exec than the one we created.
		writeJSON(w, http.StatusOK, `{"ID":"execother","Running":false,"ExitCode":0}`)
	case route == "/exec/execstuck/json" && r.Method == http.MethodGet:
		// The TTY ended, but the daemon keeps reporting the exec as running
		// until a test says it finished.
		d.mu.Lock()
		done := d.execStuckDone
		d.mu.Unlock()
		if done {
			writeJSON(w, http.StatusOK, `{"ID":"execstuck","Running":false,"ExitCode":137,"Pid":46}`)
		} else {
			writeJSON(w, http.StatusOK, `{"ID":"execstuck","Running":true,"ExitCode":0,"Pid":46}`)
		}
	case route == "/exec/execkill/json" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"ID":"execkill","Running":false,"ExitCode":0,"Pid":47}`)
	case route == "/containers/c1/stats" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{
			"id":"c1",
			"cpu_stats":{"cpu_usage":{"total_usage":300,"percpu_usage":[100,100,100,100]},"system_cpu_usage":3000,"online_cpus":2},
			"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":2000},
			"memory_stats":{"usage":1024,"limit":4096},
			"networks":{"eth0":{"rx_bytes":100,"tx_bytes":200},"eth1":{"rx_bytes":50,"tx_bytes":25}},
			"pids_stats":{"current":5},
			"blkio_stats":{"io_service_bytes_recursive":[
				{"major":8,"minor":0,"op":"read","value":1000},
				{"major":8,"minor":0,"op":"write","value":2000},
				{"major":8,"minor":0,"op":"Read","value":500}
			]}
		}`)
	case route == "/containers/c2/stats" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{
			"id":"c2",
			"cpu_stats":{"cpu_usage":{"total_usage":300,"percpu_usage":[1,2,3,4]},"system_cpu_usage":1100},
			"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":100},
			"memory_stats":{"usage":2048,"limit":8192}
		}`)
	case route == "/containers/c3/stats" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, `{"id":"c3"}`)
	case route == "/containers/missing/stats" && r.Method == http.MethodGet:
		writeErr(w, http.StatusNotFound, "No such container: missing")
	case route == "/containers/boom/stats" && r.Method == http.MethodGet:
		writeErr(w, http.StatusInternalServerError, "stats exploded")
	case route == "/events" && r.Method == http.MethodGet:
		if r.URL.Query().Get("since") == "500" {
			writeErr(w, http.StatusInternalServerError, "events exploded")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"Type":"container","Action":"start","Actor":{"ID":"cid1","Attributes":{"name":"web","image":"nginx:latest"}},"time":1700000000}`+"\n")
		_, _ = io.WriteString(w, `{"Type":"image","Action":"pull","Actor":{"ID":"sha256:abc","Attributes":{}},"time":1700000001}`+"\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
		if d.eventsClosed != nil {
			close(d.eventsClosed)
		}
		return
	case route == "/images/create" && r.Method == http.MethodPost:
		switch r.URL.Query().Get("fromImage") {
		case "docker.io/library/badimg":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"Pulling from library/badimg","id":"latest"}`+"\n")
			_, _ = io.WriteString(w, `{"errorDetail":{"code":1,"message":"pull access denied for badimg"},"error":"pull access denied for badimg"}`+"\n")
		case "docker.io/library/missingimg":
			writeErr(w, http.StatusNotFound, "pull access denied for missingimg")
		case "docker.io/library/emptybody":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		case "docker.io/library/whitespace":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "   \n")
		case "docker.io/library/interrupted":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"Pulling from library/interrupted","id":"latest"}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Downloading","id":"ab`) // truncated
		case "docker.io/library/halfdone":
			// A complete Downloading record, then EOF before the transfer
			// finished: the pull must not report success.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"Pulling from library/halfdone","id":"latest"}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Downloading","id":"layer1","progressDetail":{"current":50,"total":100}}`+"\n")
		case "docker.io/library/partial":
			// One layer completes, a second is left mid-transfer, then EOF.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"Downloading","id":"l1","progressDetail":{"current":100,"total":100}}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Downloading","id":"l2","progressDetail":{"current":50,"total":100}}`+"\n")
		case "docker.io/library/meaningless":
			// Records that carry no completion signal at all.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "{}"+"\n")
			_, _ = io.WriteString(w, "{}"+"\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"Pulling from library/nginx","id":"latest"}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Downloading","id":"abc","progressDetail":{"current":50,"total":100}}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Digest: sha256:deadbeef"}`+"\n")
			_, _ = io.WriteString(w, `{"status":"Status: Downloaded newer image for nginx:latest"}`+"\n")
		}
	case route == "/containers/create" && r.Method == http.MethodPost:
		d.saveBody(r)
		switch r.URL.Query().Get("name") {
		case "taken":
			writeErr(w, http.StatusConflict, "Conflict. The container name \"/taken\" is already in use")
		case "startfail":
			writeJSON(w, http.StatusCreated, `{"Id":"c2","Warnings":[]}`)
		default:
			writeJSON(w, http.StatusCreated, `{"Id":"newcontainerid","Warnings":[]}`)
		}
	case route == "/containers/newcontainerid/start" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeErr(w, http.StatusNotFound, "unhandled route: "+r.Method+" "+route)
	}
}

func newFakeClient(t *testing.T, apiVersion string) (*Client, *fakeDaemon) {
	t.Helper()
	d := &fakeDaemon{
		apiVersion:      apiVersion,
		execSlowStarted: make(chan struct{}),
		execSlowClosed:  make(chan struct{}),
		eventsClosed:    make(chan struct{}),
	}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	c := New(Options{Host: "tcp://" + srv.Listener.Addr().String(), Timeout: 5 * time.Second})
	t.Cleanup(func() { _ = c.Close() })
	return c, d
}

// TestNegotiationAndAllOperations runs every Engine method against the fake
// daemon while it reports API 1.56 (OrbStack's), one lower than the client's
// maximum 1.57, and checks requests were downgraded to /v1.56.
func TestNegotiationAndAllOperations(t *testing.T) {
	ctx := context.Background()
	c, d := newFakeClient(t, "1.56")

	ping, err := c.Ping(ctx)
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if ping.APIVersion != "1.56" || ping.OSType != "linux" || !ping.Experimental {
		t.Fatalf("Ping = %+v", ping)
	}

	all, err := c.ListContainers(ctx, true)
	if err != nil {
		t.Fatalf("ListContainers(all): %v", err)
	}
	if len(all) != 2 || all[0].ID == "" || all[0].Names[0] != "/web" || all[1].State != "exited" {
		t.Fatalf("ListContainers(all) = %+v", all)
	}
	running, err := c.ListContainers(ctx, false)
	if err != nil || len(running) != 1 {
		t.Fatalf("ListContainers(running) = %v, %v", len(running), err)
	}

	ins, err := c.Inspect(ctx, "c1")
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if ins.ID != "c1" || ins.Name != "/web" {
		t.Fatalf("Inspect = %+v", ins)
	}

	if err := c.Start(ctx, "c1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	timeout := 5
	if err := c.Stop(ctx, "c1", &timeout); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := c.Restart(ctx, "c1", nil); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if err := c.Remove(ctx, "c1", RemoveOptions{Force: true, RemoveVolumes: true}); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	stream, err := c.Logs(ctx, "c1", LogOptions{})
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	data, err := io.ReadAll(stream)
	_ = stream.Close()
	if err != nil || string(data) != "line one\nline two\n" {
		t.Fatalf("Logs = %q, %v", data, err)
	}
	if !d.hasRequest("GET /v1.56/containers/c1/logs", "stdout=1") || !d.hasRequest("GET /v1.56/containers/c1/logs", "stderr=1") {
		t.Fatalf("Logs query missing stdout/stderr; requests: %v", d.full)
	}

	imgs, err := c.ListImages(ctx, true)
	if err != nil || len(imgs) != 1 || imgs[0].ID != "sha256:aaa" {
		t.Fatalf("ListImages = %+v, %v", imgs, err)
	}
	if err := c.RemoveImage(ctx, "sha256:aaa", ImageRemoveOptions{Force: true}); err != nil {
		t.Fatalf("RemoveImage: %v", err)
	}
	if !d.hasRequest("DELETE /v1.56/images/sha256:aaa", "force=1") || !d.hasRequest("DELETE /v1.56/images/sha256:aaa", "noprune=1") {
		t.Fatalf("RemoveImage query flags missing; requests: %v", d.full)
	}
	prune, err := c.PruneImages(ctx)
	if err != nil || prune.Deleted != 2 || prune.Reclaimed != 2048 {
		t.Fatalf("PruneImages = %+v, %v", prune, err)
	}
	if !d.hasRequest("POST /v1.56/images/prune", "") {
		t.Fatalf("PruneImages request missing; requests: %v", d.full)
	}
	vols, err := c.ListVolumes(ctx)
	if err != nil || len(vols) != 1 || vols[0].Name != "pgdata" {
		t.Fatalf("ListVolumes = %+v, %v", vols, err)
	}
	if err := c.RemoveVolume(ctx, "pgdata", false); err != nil {
		t.Fatalf("RemoveVolume: %v", err)
	}
	if !d.hasRequest("DELETE /v1.56/volumes/pgdata", "") {
		t.Fatalf("RemoveVolume request missing; requests: %v", d.full)
	}
	nets, err := c.ListNetworks(ctx)
	if err != nil || len(nets) != 1 || nets[0].Name != "bridge" {
		t.Fatalf("ListNetworks = %+v, %v", nets, err)
	}
	info, err := c.Info(ctx)
	if err != nil || info.Containers != 5 || info.OperatingSystem != "OrbStack" || info.ServerVersion != "29.8.2" {
		t.Fatalf("Info = %+v, %v", info, err)
	}

	// Every versioned request must carry the negotiated API version.
	for _, req := range d.seen() {
		if strings.HasPrefix(req, "HEAD /_ping") || strings.HasPrefix(req, "GET /_ping") {
			continue
		}
		if !strings.Contains(req, "/v1.56/") {
			t.Errorf("request %q was not downgraded to /v1.56", req)
		}
	}
	if !d.hasRequest("GET /v1.56/containers/json", "all=1") {
		t.Errorf("ListContainers(all) query missing all=1; requests: %v", d.full)
	}
	if !d.hasRequest("GET /v1.56/containers/json", "") {
		t.Errorf("ListContainers(running) request missing")
	}
}

func TestTypedErrorsFromDaemon(t *testing.T) {
	ctx := context.Background()
	c, _ := newFakeClient(t, "1.56")

	_, err := c.Inspect(ctx, "missing")
	de, ok := AsError(err)
	if !ok || de.Kind != KindNotFound || !IsNotFound(err) {
		t.Fatalf("Inspect(missing) err = %#v", err)
	}
	if de.Message == "" || !strings.Contains(de.Message, "No such container: missing") {
		t.Fatalf("not-found message = %q", de.Message)
	}
	if de.Op != "Inspect" || de.Host == "" || de.Err == nil {
		t.Fatalf("not-found error fields = %+v", de)
	}

	_, err = c.Inspect(ctx, "boom")
	if KindOf(err) != KindInternal {
		t.Fatalf("Inspect(boom) kind = %v, err = %v", KindOf(err), err)
	}
	if msg := UserMessage(err); !strings.Contains(msg, "boom") {
		t.Fatalf("internal message = %q", msg)
	}

	err = c.Start(ctx, "c2")
	if KindOf(err) != KindConflict || !strings.Contains(UserMessage(err), "already running") {
		t.Fatalf("Start(c2) = %v (kind %v)", err, KindOf(err))
	}

	err = c.Remove(ctx, "c2", RemoveOptions{})
	if KindOf(err) != KindConflict || !strings.Contains(UserMessage(err), "cannot remove a running container") {
		t.Fatalf("Remove(c2) = %v (kind %v)", err, KindOf(err))
	}

	err = c.RemoveImage(ctx, "missing", ImageRemoveOptions{})
	if KindOf(err) != KindNotFound || !strings.Contains(UserMessage(err), "No such image: missing") {
		t.Fatalf("RemoveImage(missing) = %v (kind %v)", err, KindOf(err))
	}
	err = c.RemoveVolume(ctx, "used", false)
	if KindOf(err) != KindConflict || !strings.Contains(UserMessage(err), "volume is in use") {
		t.Fatalf("RemoveVolume(used) = %v (kind %v)", err, KindOf(err))
	}

	// Empty IDs are rejected before any request is sent.
	if _, err := c.Inspect(ctx, "  "); KindOf(err) != KindInvalid {
		t.Fatalf("Inspect(empty) kind = %v", KindOf(err))
	}
	if err := c.Remove(ctx, "", RemoveOptions{}); KindOf(err) != KindInvalid {
		t.Fatalf("Remove(empty) kind = %v", KindOf(err))
	}
	if _, err := c.Logs(ctx, "", LogOptions{}); KindOf(err) != KindInvalid {
		t.Fatalf("Logs(empty) kind = %v", KindOf(err))
	}
	if err := c.RemoveImage(ctx, "", ImageRemoveOptions{}); KindOf(err) != KindInvalid {
		t.Fatalf("RemoveImage(empty) kind = %v", KindOf(err))
	}
	if err := c.RemoveVolume(ctx, "", false); KindOf(err) != KindInvalid {
		t.Fatalf("RemoveVolume(empty) kind = %v", KindOf(err))
	}
}

func TestUnreachableDaemonEveryMethodReturnsTypedError(t *testing.T) {
	// A unix socket that does not exist: connection fails immediately. The
	// path stays short because unix socket paths are capped at ~104 bytes.
	host := "unix:///tmp/dockhand-missing-" + strconv.Itoa(os.Getpid()) + ".sock"
	c := New(Options{Host: host, Timeout: 2 * time.Second})
	defer func() { _ = c.Close() }()
	ctx := context.Background()

	calls := map[string]func() error{
		"Ping":           func() error { _, err := c.Ping(ctx); return err },
		"ListContainers": func() error { _, err := c.ListContainers(ctx, true); return err },
		"Inspect":        func() error { _, err := c.Inspect(ctx, "c1"); return err },
		"Start":          func() error { return c.Start(ctx, "c1") },
		"Stop":           func() error { return c.Stop(ctx, "c1", nil) },
		"Restart":        func() error { return c.Restart(ctx, "c1", nil) },
		"Remove":         func() error { return c.Remove(ctx, "c1", RemoveOptions{}) },
		"Logs":           func() error { _, err := c.Logs(ctx, "c1", LogOptions{}); return err },
		"ListImages":     func() error { _, err := c.ListImages(ctx, true); return err },
		"ListVolumes":    func() error { _, err := c.ListVolumes(ctx); return err },
		"ListNetworks":   func() error { _, err := c.ListNetworks(ctx); return err },
		"Info":           func() error { _, err := c.Info(ctx); return err },
		"RemoveImage":    func() error { return c.RemoveImage(ctx, "sha256:aaa", ImageRemoveOptions{}) },
		"PruneImages":    func() error { _, err := c.PruneImages(ctx); return err },
		"RemoveVolume":   func() error { return c.RemoveVolume(ctx, "pgdata", false) },
		"Exec": func() error {
			_, err := c.Exec(ctx, "c1", []string{"echo", "hi"}, false)
			return err
		},
		"Stats": func() error { _, err := c.Stats(ctx, "c1"); return err },
		"Events": func() error {
			stream, err := c.Events(ctx, "")
			if err != nil {
				return err
			}
			select {
			case err := <-stream.Err:
				return err
			case <-time.After(5 * time.Second):
				return errors.New("no error delivered by the events stream")
			}
		},
		"ImagePull": func() error {
			_, err := c.ImagePull(ctx, "nginx:latest", nil)
			return err
		},
		"ContainerCreate": func() error {
			_, err := c.ContainerCreate(ctx, ContainerSpec{Image: "nginx:latest"})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatalf("%s succeeded against a missing socket", name)
			}
			de, ok := AsError(err)
			if !ok {
				t.Fatalf("%s returned %T, want *Error", name, err)
			}
			if de.Kind != KindUnavailable {
				t.Fatalf("%s kind = %v, want %v (err: %v)", name, de.Kind, KindUnavailable, err)
			}
			if de.Op != name {
				t.Errorf("%s Op = %q", name, de.Op)
			}
			if !strings.Contains(de.Message, "Cannot reach the Docker daemon") || !strings.Contains(de.Message, host) {
				t.Errorf("%s message = %q", name, de.Message)
			}
			if got := UserMessage(err); got != de.Message {
				t.Errorf("%s UserMessage = %q, want %q", name, got, de.Message)
			}
		})
	}
}

func TestRawReceiveDoesNotPanic(t *testing.T) {
	ctx := context.Background()
	var nilClient *Client
	if _, err := nilClient.Ping(ctx); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client Ping kind = %v", KindOf(err))
	}
	if err := nilClient.Close(); err != nil {
		t.Fatalf("nil client Close = %v", err)
	}
	if nilClient.Host() != "" {
		t.Fatalf("nil client Host = %q", nilClient.Host())
	}

	zero := &Client{}
	if _, err := zero.ListContainers(ctx, true); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client ListContainers kind = %v", KindOf(err))
	}
	if err := zero.Start(ctx, "c1"); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client Start kind = %v", KindOf(err))
	}
	if _, err := zero.Logs(ctx, "c1", LogOptions{}); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client Logs kind = %v", KindOf(err))
	}

	// The Phase 2 methods honor the same nil/zero-client contract.
	if _, err := nilClient.Exec(ctx, "c1", []string{"echo"}, false); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client Exec kind = %v", KindOf(err))
	}
	if _, err := zero.Exec(ctx, "c1", []string{"echo"}, false); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client Exec kind = %v", KindOf(err))
	}
	if _, err := nilClient.Stats(ctx, "c1"); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client Stats kind = %v", KindOf(err))
	}
	if _, err := zero.Stats(ctx, "c1"); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client Stats kind = %v", KindOf(err))
	}
	if _, err := nilClient.Events(ctx, ""); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client Events kind = %v", KindOf(err))
	}
	if _, err := zero.Events(ctx, ""); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client Events kind = %v", KindOf(err))
	}
	if _, err := nilClient.ImagePull(ctx, "nginx:latest", nil); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client ImagePull kind = %v", KindOf(err))
	}
	if _, err := zero.ImagePull(ctx, "nginx:latest", nil); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client ImagePull kind = %v", KindOf(err))
	}
	if _, err := nilClient.ContainerCreate(ctx, ContainerSpec{Image: "nginx:latest"}); KindOf(err) != KindUnavailable {
		t.Fatalf("nil client ContainerCreate kind = %v", KindOf(err))
	}
	if _, err := zero.ContainerCreate(ctx, ContainerSpec{Image: "nginx:latest"}); KindOf(err) != KindUnavailable {
		t.Fatalf("zero client ContainerCreate kind = %v", KindOf(err))
	}

	// A malformed endpoint fails at construction time but still yields typed
	// errors from every method.
	bad := New(Options{Host: "://bad"})
	if bad.Host() != "://bad" {
		t.Fatalf("bad Host = %q", bad.Host())
	}
	_, err := bad.Ping(ctx)
	de, ok := AsError(err)
	if !ok || de.Kind != KindInvalid {
		t.Fatalf("bad client Ping = %#v", err)
	}
	if de.Message == "" {
		t.Fatal("bad client Ping has empty message")
	}
	if err := bad.Close(); err != nil {
		t.Fatalf("bad client Close = %v", err)
	}
}

func TestTimeout(t *testing.T) {
	d := &fakeDaemon{apiVersion: "1.56", slow: make(chan struct{})}
	srv := httptest.NewServer(d)
	defer srv.Close()
	defer close(d.slow)

	c := New(Options{Host: "tcp://" + srv.Listener.Addr().String(), Timeout: 100 * time.Millisecond})
	defer func() { _ = c.Close() }()

	start := time.Now()
	_, err := c.ListContainers(context.Background(), true)
	if KindOf(err) != KindTimeout {
		t.Fatalf("ListContainers on slow daemon = %v (kind %v)", err, KindOf(err))
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
}

func TestCanceledContext(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.ListContainers(ctx, true)
	if KindOf(err) != KindCanceled && KindOf(err) != KindTimeout {
		t.Fatalf("canceled ListContainers kind = %v, err = %v", KindOf(err), err)
	}
}

func TestErrorHelpers(t *testing.T) {
	if KindOf(nil) != "" || UserMessage(nil) != "" || IsNotFound(nil) {
		t.Fatal("nil error helpers returned non-zero values")
	}
	if _, ok := AsError(errors.New("plain")); ok {
		t.Fatal("plain error should not be a *Error")
	}
	if got := UserMessage(errors.New("plain")); got != "plain" {
		t.Fatalf("UserMessage(plain) = %q", got)
	}
	custom := &Error{Op: "Inspect", Kind: KindNotFound, Message: "gone", Err: errors.New("cause")}
	if !IsNotFound(custom) || UserMessage(custom) != "gone" {
		t.Fatalf("custom error helpers failed")
	}
	if !strings.Contains(custom.Error(), "Inspect") || !strings.Contains(custom.Error(), "cause") {
		t.Fatalf("custom Error() = %q", custom.Error())
	}
	if !errors.Is(custom, errors.Unwrap(custom)) && custom.Unwrap() == nil {
		t.Fatal("Unwrap lost the cause")
	}
}
