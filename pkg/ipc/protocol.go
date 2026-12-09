package ipc

import (
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ProtocolVersion        = 1
	MaxRequestBytes        = 1048576
	MaxResponseBytes       = 4194304
	MaxConcurrentWorkers   = 8
	StreamTimeout          = 120 * time.Second
	TransportUnixName      = "unix-stream-framed-v1"
	TransportTCPName       = "tcp-loopback-auth-framed-v1"
)

type TransportConfig struct {
	IsTCP      bool
	SocketPath string
	TCPPort    uint16
	TCPToken   string
}

func (t TransportConfig) Name() string {
	if t.IsTCP {
		return TransportTCPName
	}
	return TransportUnixName
}

// DefaultTransportFromEnv resolves HAUMEA_ENGINE_TCP_PORT+TOKEN or HAUMEA_ENGINE_SOCKET / ~/.cache/haumea-agent.sock.
func DefaultTransportFromEnv(overrideSocket string) TransportConfig {
	portStr := os.Getenv("HAUMEA_ENGINE_TCP_PORT")
	token := os.Getenv("HAUMEA_ENGINE_TOKEN")
	if portStr != "" && len(token) >= 32 && len(token) <= 256 && !strings.ContainsAny(token, "\r\n") {
		if p, err := strconv.ParseUint(portStr, 10, 16); err == nil && p > 0 {
			return TransportConfig{IsTCP: true, TCPPort: uint16(p), TCPToken: token}
		}
	}
	sock := overrideSocket
	if sock == "" {
		sock = os.Getenv("HAUMEA_ENGINE_SOCKET")
	}
	if sock == "" {
		home := os.Getenv("HOME")
		if home == "" {
			home = "/tmp"
		}
		sock = filepath.Join(home, ".cache", "haumea-agent.sock")
	}
	return TransportConfig{SocketPath: sock}
}

// DecodeAgentText decodes \\, \n, \r, \t, and \xHH escapes preserving UTF-8.
func DecodeAgentText(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case '\\':
				out = append(out, '\\')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'x':
				if i+2 < len(s) {
					if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						out = append(out, byte(v))
						i += 2
						continue
					}
				}
				out = append(out, '\\', 'x')
			default:
				out = append(out, '\\', s[i])
			}
		} else {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func parseKV(fields []string) map[string]string {
	kv := map[string]string{}
	for _, f := range fields {
		if eq := strings.IndexByte(f, '='); eq > 0 {
			kv[f[:eq]] = DecodeAgentText(f[eq+1:])
		}
	}
	return kv
}

func parseBoolFlag(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func buildEnvelope(sceneRev uint32, reqID string, ok bool, body map[string]any, errMsg string) []byte {
	env := map[string]any{
		"protocol_version": ProtocolVersion,
		"scene_revision":   sceneRev,
		"request_id":       reqID,
		"ok":               ok,
	}
	if ok {
		for k, v := range body {
			env[k] = v
		}
	} else {
		env["error"] = errMsg
		for k, v := range body {
			env[k] = v
		}
	}
	b, _ := json.Marshal(env)
	return append(b, '\n')
}

func writeFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxResponseBytes {
		payload = buildEnvelope(0, "", false, nil, "response exceeds max_response_bytes")
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader, maxLen int) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	sz := int(binary.BigEndian.Uint32(hdr[:]))
	if sz <= 0 || sz > maxLen {
		return nil, errors.New("invalid frame length")
	}
	buf := make([]byte, sz)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

type Server struct {
	listener  net.Listener
	transport TransportConfig
	state     *EngineState
	wg        sync.WaitGroup
	sem       chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *Server) Addr() string { return s.listener.Addr().String() }

func (s *Server) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.closed)
		err = s.listener.Close()
		s.wg.Wait()
		if !s.transport.IsTCP && s.transport.SocketPath != "" {
			_ = os.Remove(s.transport.SocketPath)
		}
	})
	return err
}

// StartServer binds the HAUMEA_IPC/1 Unix or TCP listener and begins serving requests.
func StartServer(state *EngineState, cfg TransportConfig) (*Server, error) {
	var (
		ln  net.Listener
		err error
	)
	if cfg.IsTCP {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.TCPPort))
	} else {
		parent := filepath.Dir(cfg.SocketPath)
		if err = os.MkdirAll(parent, 0o700); err != nil {
			return nil, err
		}
		_ = os.Remove(cfg.SocketPath)
		ln, err = net.Listen("unix", cfg.SocketPath)
		if err == nil {
			_ = os.Chmod(cfg.SocketPath, 0o600)
			state.Mu.Lock()
			state.SocketPath = cfg.SocketPath
			state.Mu.Unlock()
		}
	}
	if err != nil {
		return nil, err
	}
	srv := &Server{
		listener:  ln,
		transport: cfg,
		state:     state,
		sem:       make(chan struct{}, MaxConcurrentWorkers),
		closed:    make(chan struct{}),
	}
	srv.wg.Add(1)
	go srv.acceptLoop()
	return srv, nil
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
				continue
			}
		}
		select {
		case s.sem <- struct{}{}:
			s.wg.Add(1)
			go func(c net.Conn) {
				defer func() {
					<-s.sem
					s.wg.Done()
				}()
				s.serveConn(c)
			}(conn)
		default:
			s.serveConn(conn)
		}
	}
}

func (s *Server) serveConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(StreamTimeout))
	raw, err := readFrame(conn, MaxRequestBytes)
	if err != nil {
		return
	}
	resp := s.processPayload(string(raw))
	_ = writeFrame(conn, resp)
}

func (s *Server) processPayload(payload string) []byte {
	norm := strings.ReplaceAll(payload, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	lines := strings.Split(norm, "\n")
	idx := 0

	if s.transport.IsTCP {
		if idx >= len(lines) || !strings.HasPrefix(lines[idx], "HAUMEA_AUTH/1 ") {
			return buildEnvelope(s.sceneRev(), "", false, nil, "authentication failed")
		}
		got := strings.TrimPrefix(lines[idx], "HAUMEA_AUTH/1 ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.transport.TCPToken)) != 1 {
			return buildEnvelope(s.sceneRev(), "", false, nil, "authentication failed")
		}
		idx++
	}

	if idx >= len(lines) || lines[idx] != "HAUMEA_IPC/1" {
		return buildEnvelope(s.sceneRev(), "", false, nil, "invalid protocol header")
	}
	idx++
	if idx+2 > len(lines) {
		return buildEnvelope(s.sceneRev(), "", false, nil, "missing request_id or command")
	}
	reqID := lines[idx]
	cmd := lines[idx+1]
	fields := lines[idx+2:]
	agent := ""
	if at := strings.IndexByte(reqID, '@'); at >= 0 {
		agent = reqID[at+1:]
	}

	body, errExtra, mutated, err := HandleCommand(s.state, s.transport.Name(), agent, cmd, fields)
	if mutated {
		s.state.NotifyChange()
	}
	rev := s.sceneRev()
	if err != nil {
		return buildEnvelope(rev, reqID, false, errExtra, err.Error())
	}
	return buildEnvelope(rev, reqID, true, body, "")
}

func (s *Server) sceneRev() uint32 {
	s.state.Mu.Lock()
	defer s.state.Mu.Unlock()
	return s.state.SceneRevision
}
