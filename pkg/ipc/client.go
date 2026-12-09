package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// Client sends HAUMEA_IPC/1 framed requests over Unix socket or authenticated TCP.
type Client struct {
	Transport TransportConfig
	Agent     string
	seq       atomic.Uint64
}

func NewClient(cfg TransportConfig, agent string) *Client {
	return &Client{Transport: cfg, Agent: agent}
}

func (c *Client) dial() (net.Conn, error) {
	if c.Transport.IsTCP {
		return net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.Transport.TCPPort), 5*time.Second)
	}
	return net.DialTimeout("unix", c.Transport.SocketPath, 5*time.Second)
}

// Call executes one IPC command and decodes its JSON response envelope.
func (c *Client) Call(command string, fields []string) (map[string]any, error) {
	conn, err := c.dial()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return c.callConn(conn, command, fields)
}

func (c *Client) callConn(conn net.Conn, command string, fields []string) (map[string]any, error) {
	_ = conn.SetDeadline(time.Now().Add(StreamTimeout))

	reqID := fmt.Sprintf("req%d", c.seq.Add(1))
	if c.Agent != "" {
		reqID += "@" + c.Agent
	}
	var sb strings.Builder
	if c.Transport.IsTCP {
		sb.WriteString("HAUMEA_AUTH/1 ")
		sb.WriteString(c.Transport.TCPToken)
		sb.WriteByte('\n')
	}
	sb.WriteString("HAUMEA_IPC/1\n")
	sb.WriteString(reqID)
	sb.WriteByte('\n')
	sb.WriteString(command)
	sb.WriteByte('\n')
	for _, f := range fields {
		sb.WriteString(f)
		sb.WriteByte('\n')
	}
	if err := writeFrame(conn, []byte(sb.String())); err != nil {
		return nil, err
	}
	raw, err := readFrame(conn, MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if ok, _ := resp["ok"].(bool); !ok {
		msg, _ := resp["error"].(string)
		if msg == "" {
			msg = "ipc request failed"
		}
		return resp, errors.New(msg)
	}
	return resp, nil
}
