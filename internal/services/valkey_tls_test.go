package services

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// valkeyTLSBackend answers the fixture's in-container readiness commands.
type valkeyTLSBackend struct {
	fakeBackend
	replicaLinked bool
	execEnv       []map[string]string
}

func (backend *valkeyTLSBackend) run(ctx context.Context, name string, args []string, environment map[string]string, stdout, stderr io.Writer) error {
	if err := backend.fakeBackend.run(ctx, name, args, environment, stdout, stderr); err != nil {
		return err
	}
	if len(args) == 0 || args[0] != "exec" {
		return nil
	}
	backend.execEnv = append(backend.execEnv, clone(environment))
	switch {
	case slices.Contains(args, "PING"):
		_, _ = io.WriteString(stdout, "PONG\n")
	case slices.Contains(args, "replication") && backend.replicaLinked:
		_, _ = io.WriteString(stdout, "role:slave\r\nmaster_link_status:up\r\n")
	case slices.Contains(args, "replication"):
		_, _ = io.WriteString(stdout, "role:slave\r\nmaster_link_status:down\r\n")
	}
	return nil
}

func TestManagerStartsTLSValkeyPrimaryAndReplica(t *testing.T) {
	backend := &valkeyTLSBackend{replicaLinked: true}
	workspace := t.TempDir()
	password := strings.Repeat("b", 48)
	manager := Manager{
		Process: backend.run, Token: fixedToken, Wait: successfulWait, Workspace: workspace,
		Secret: func(size int) (string, error) { return strings.Repeat("b", size*2), nil },
	}
	lease, err := manager.Start(context.Background(), []string{"valkey-tls"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	directory := filepath.Join(workspace, "valkey-tls-task")
	wantEnvironment := map[string]string{
		"VALKEY_TLS_ADDRESS":          "127.0.0.1:40001",
		"VALKEY_TLS_ENDPOINT":         "rediss://localhost:40001",
		"VALKEY_TLS_REPLICA_ADDRESS":  "127.0.0.1:40002",
		"VALKEY_TLS_REPLICA_ENDPOINT": "rediss://localhost:40002",
		"VALKEY_TLS_SERVER_NAME":      "localhost",
		"VALKEY_TLS_CA_FILE":          filepath.Join(directory, "ca.crt"),
		"VALKEY_TLS_PASSWORD_FILE":    filepath.Join(directory, "password"),
	}
	if !reflect.DeepEqual(lease.Environment(), wantEnvironment) {
		t.Fatalf("Environment() = %#v", lease.Environment())
	}
	if lease.Identities()["valkey-tls"] != identity(valkeyImage) {
		t.Fatalf("Identities() = %#v", lease.Identities())
	}
	commands := strings.Join(backend.commands, "\n")
	for _, expected := range []string{
		"docker network create --label golib.task=task golib-valkey-tls-task",
		"docker create --name golib-valkey-tls-task-primary --network golib-valkey-tls-task",
		"docker cp " + filepath.Join(directory, "primary.conf") + " golib-valkey-tls-task-primary:/etc/valkey.conf",
		"docker cp " + filepath.Join(directory, "replica.conf") + " golib-valkey-tls-task-replica:/etc/valkey.conf",
		"docker start golib-valkey-tls-task-primary", "docker start golib-valkey-tls-task-replica",
		"type=tmpfs,destination=/data", "target=/fixture,readonly",
		"-p 127.0.0.1::6379", "valkey-cli --tls --cacert /fixture/ca.crt --sni localhost PING",
		"valkey-cli --tls --cacert /fixture/ca.crt --sni localhost INFO replication",
	} {
		if !strings.Contains(commands, expected) {
			t.Fatalf("commands lack %q:\n%s", expected, commands)
		}
	}
	if strings.Contains(commands, password) {
		t.Fatal("the generated password reached a command argument")
	}
	if len(backend.execEnv) != 2 || backend.execEnv[0]["REDISCLI_AUTH"] != password || backend.execEnv[1]["REDISCLI_AUTH"] != password {
		t.Fatalf("readiness environment = %#v", backend.execEnv)
	}

	files := readValkeyTLSFixture(t, directory)
	if string(files["password"]) != password {
		t.Fatal("password file does not hold the generated password")
	}
	for name, mode := range map[string]os.FileMode{"server.key": 0o600, "password": 0o600, "primary.conf": 0o600, "replica.conf": 0o600, "ca.crt": 0o644} {
		info, err := os.Stat(filepath.Join(directory, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("%s mode = %v, want %v", name, info.Mode().Perm(), mode)
		}
	}
	primary, replica := string(files["primary.conf"]), string(files["replica.conf"])
	for _, line := range []string{"port 0", "tls-port 6379", "tls-auth-clients no", "requirepass " + password} {
		if !strings.Contains(primary, line+"\n") || !strings.Contains(replica, line+"\n") {
			t.Fatalf("configuration lacks %q", line)
		}
	}
	if !strings.Contains(primary, "enable-debug-command yes\n") || strings.Contains(replica, "enable-debug-command") {
		t.Fatal("only the primary may allow DEBUG RESTART")
	}
	for _, line := range []string{"tls-replication yes", "masterauth " + password, "replicaof golib-valkey-tls-task-primary 6379"} {
		if !strings.Contains(replica, line+"\n") || strings.Contains(primary, line) {
			t.Fatalf("replica configuration lacks %q or primary has it", line)
		}
	}
	verifyValkeyTLSCertificate(t, files["ca.crt"], files["server.crt"])

	if err := lease.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if removed := backend.removed(); !reflect.DeepEqual(removed, []string{"golib-valkey-tls-task-replica", "golib-valkey-tls-task-primary"}) {
		t.Fatalf("removed = %#v", removed)
	}
	if !strings.Contains(strings.Join(backend.commands, "\n"), "docker network rm golib-valkey-tls-task") {
		t.Fatal("Close() kept the fixture network")
	}
}

func readValkeyTLSFixture(t *testing.T, directory string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	for _, name := range []string{"ca.crt", "server.crt", "server.key", "password", "primary.conf", "replica.conf"} {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		files[name] = data
	}
	return files
}

// The certificate must verify for localhost and fail for 127.0.0.1, which is
// what lets consumers prove server-name verification against the fixture.
func verifyValkeyTLSCertificate(t *testing.T, authorityPEM, serverPEM []byte) {
	t.Helper()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(authorityPEM) {
		t.Fatal("CA file is not a PEM certificate")
	}
	block, _ := pem.Decode(serverPEM)
	if block == nil {
		t.Fatal("server certificate is not PEM")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	options := x509.VerifyOptions{Roots: roots, DNSName: "localhost", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if _, err := certificate.Verify(options); err != nil {
		t.Fatalf("server certificate does not verify for localhost: %v", err)
	}
	options.DNSName = "127.0.0.1"
	if _, err := certificate.Verify(options); err == nil {
		t.Fatal("server certificate also verifies for 127.0.0.1")
	}
	if time.Until(certificate.NotAfter) > 25*time.Hour {
		t.Fatal("server certificate outlives one fixture day")
	}
}

func TestManagerTLSValkeyFailsWhenReplicaNeverLinks(t *testing.T) {
	backend := &valkeyTLSBackend{}
	manager := Manager{
		Process: backend.run, Token: fixedToken, Wait: successfulWait, Workspace: t.TempDir(), Attempts: 2,
	}
	lease, err := manager.Start(context.Background(), []string{"valkey-tls"})
	if lease != nil || err == nil || !strings.Contains(err.Error(), "replica did not follow its primary") {
		t.Fatalf("Start() = %v, %v", lease, err)
	}
	if removed := backend.removed(); !reflect.DeepEqual(removed, []string{"golib-valkey-tls-task-replica", "golib-valkey-tls-task-primary"}) {
		t.Fatalf("failed start removed = %#v", removed)
	}
	if !strings.Contains(strings.Join(backend.commands, "\n"), "docker network rm golib-valkey-tls-task") {
		t.Fatal("failed start kept the fixture network")
	}
}

func TestManagerTLSValkeyFailsBeforeDockerWhenFilesFail(t *testing.T) {
	backend := &valkeyTLSBackend{}
	files := &recordingServiceFiles{failureOperation: "write", failureAt: 3}
	manager := Manager{Process: backend.run, Token: fixedToken, Wait: successfulWait, Workspace: t.TempDir(), Files: files}
	lease, err := manager.Start(context.Background(), []string{"valkey-tls"})
	if lease != nil || err == nil || !strings.Contains(err.Error(), "write TLS Valkey server.key") {
		t.Fatalf("Start() = %v, %v", lease, err)
	}
	if len(backend.commands) != 0 {
		t.Fatalf("file failure still ran %q", backend.commands)
	}
}

func TestManagerTLSValkeyRejectsUnusableInputs(t *testing.T) {
	for name, manager := range map[string]Manager{
		"relative workspace": {Workspace: "relative"},
		"malformed secret":   {Workspace: "/absolute", Secret: func(int) (string, error) { return "short", nil }},
		"secret failure":     {Workspace: "/absolute", Secret: func(int) (string, error) { return "", errors.New("no entropy") }},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &valkeyTLSBackend{}
			manager.Process, manager.Token, manager.Wait = backend.run, fixedToken, successfulWait
			if lease, err := manager.Start(context.Background(), []string{"valkey-tls"}); lease != nil || err == nil {
				t.Fatalf("Start() = %v, %v", lease, err)
			}
			if len(backend.commands) != 0 {
				t.Fatalf("rejected input still ran %q", backend.commands)
			}
		})
	}
}
