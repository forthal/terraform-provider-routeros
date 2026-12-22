package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"time"
)

// On its first boot RouterOS adds a DHCP client. Since 7.26 it goes to the
// first ethernet interface that has link at that moment, and in about 5 of
// 100 boots ether1 gets its link later than another one. That router has its
// address on a network without forwarded ports, and never answers. So the
// links of ether2-ether4 stay down until the router answers on ether1.

// isolatedNICs are the QEMU network backends of ether2-ether4 (qemuArgs).
var isolatedNICs = []string{"n1", "n2", "n3"}

// qmpArgs are the QEMU options of its control socket (QMP), which sets the
// links; empty when the path is too long for a socket.
func qmpArgs(dir string) []string {
	sock := filepath.Join(dir, "qmp.sock")
	if len(sock) > maxSocketPath {
		return nil
	}
	return []string{"-qmp", "unix:" + sock + ",server=on,wait=off"}
}

// setLinks sets the links of ether2-ether4 over QMP.
func setLinks(ctx context.Context, sock string, up bool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)

	in, out := json.NewDecoder(conn), json.NewEncoder(conn)
	var greeting struct{ QMP json.RawMessage }
	if err := in.Decode(&greeting); err != nil {
		return err
	}
	if greeting.QMP == nil {
		return errors.New("no QMP greeting")
	}
	run := func(cmd map[string]any) error {
		if err := out.Encode(cmd); err != nil {
			return err
		}
		for {
			var answer struct {
				Return json.RawMessage
				Error  *struct{ Desc string }
			}
			if err := in.Decode(&answer); err != nil {
				return err
			}
			switch {
			case answer.Error != nil:
				return errors.New(answer.Error.Desc)
			case answer.Return != nil:
				return nil
			} // else an event
		}
	}
	if err := run(map[string]any{"execute": "qmp_capabilities"}); err != nil {
		return err
	}
	for _, id := range isolatedNICs {
		if err := run(map[string]any{"execute": "set_link",
			"arguments": map[string]any{"name": id, "up": up}}); err != nil {
			return fmt.Errorf("set_link %s: %w", id, err)
		}
	}
	return nil
}
