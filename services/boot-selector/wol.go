package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	wakePath       = "/wake"
	defaultWakeTTL = "120"
	wakeCooldown   = 15 * time.Second
	wakeTimeout    = 2 * time.Second
	magicPacketLen = 102
	wakeSent       = byte(1)
)

type wakeClient struct {
	socket string
	packet [magicPacketLen]byte
}

func magicPacket(text string) ([magicPacketLen]byte, error) {
	var packet [magicPacketLen]byte
	mac, err := net.ParseMAC(text)
	if err != nil || len(mac) != 6 || mac[0]&1 != 0 || bytes.Equal(mac, make([]byte, 6)) {
		return packet, errors.New("WOL_MAC must be a nonzero unicast Ethernet MAC")
	}
	for i := 0; i < 6; i++ {
		packet[i] = 0xff
	}
	for i := 6; i < len(packet); i += 6 {
		copy(packet[i:], mac)
	}
	return packet, nil
}

func wakeConfig() (*wakeClient, error) {
	socket, mac := os.Getenv("WOL_SOCKET"), os.Getenv("WOL_MAC")
	if socket == "" && mac == "" {
		return nil, nil
	}
	if !filepath.IsAbs(socket) {
		return nil, errors.New("WOL_SOCKET must be an absolute path")
	}
	packet, err := magicPacket(mac)
	if err != nil {
		return nil, err
	}
	return &wakeClient{socket: socket, packet: packet}, nil
}

func (c *wakeClient) send() error {
	conn, err := net.DialTimeout("unix", c.socket, wakeTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(wakeTimeout)); err != nil {
		return err
	}
	if _, err := conn.Write(c.packet[:]); err != nil {
		return err
	}
	if err := conn.(*net.UnixConn).CloseWrite(); err != nil {
		return err
	}
	var reply [1]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return err
	}
	if reply[0] != wakeSent {
		return errors.New("wake relay rejected the packet")
	}
	return nil
}

func wakeListener(socket string) (*net.UnixListener, error) {
	info, err := os.Lstat(socket)
	if err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("WOL_SOCKET already exists and is not a Unix socket")
		}
		conn, dialErr := net.DialTimeout("unix", socket, 250*time.Millisecond)
		if dialErr == nil {
			conn.Close()
			return nil, errors.New("wake relay already listens on WOL_SOCKET")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, dialErr
		}
		if err := os.Remove(socket); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	oldMask := syscall.Umask(0o177)
	defer syscall.Umask(oldMask)
	return net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
}

func broadcastConnection(address string) (net.Conn, error) {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !target.Addr().Is4() || target.Port() == 0 {
		return nil, errors.New("WOL_BROADCAST must be an IPv4 address and UDP port")
	}
	dialer := net.Dialer{Timeout: wakeTimeout, Control: func(_, _ string, raw syscall.RawConn) error {
		var sockErr error
		err := raw.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
		return errors.Join(err, sockErr)
	}}
	return dialer.DialContext(context.Background(), "udp4", target.String())
}

func relayWake(conn net.Conn, expected [magicPacketLen]byte, udp io.Writer) error {
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(wakeTimeout)); err != nil {
		return err
	}
	packet, err := io.ReadAll(io.LimitReader(conn, magicPacketLen+1))
	if err != nil {
		return err
	}
	if !bytes.Equal(packet, expected[:]) {
		return errors.New("invalid wake packet")
	}
	n, err := udp.Write(packet)
	if err != nil {
		return err
	}
	if n != len(packet) {
		return io.ErrShortWrite
	}
	_, err = conn.Write([]byte{wakeSent})
	return err
}

func runWakeRelay() error {
	config, err := wakeConfig()
	if err != nil {
		return err
	}
	if config == nil {
		return errors.New("WOL_SOCKET and WOL_MAC are required for relay mode")
	}
	udp, err := broadcastConnection(os.Getenv("WOL_BROADCAST"))
	if err != nil {
		return err
	}
	defer udp.Close()
	listener, err := wakeListener(config.socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	log.Print("Wake relay listening on private Unix socket")
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return fmt.Errorf("accept wake request: %w", err)
		}
		if err := udp.SetWriteDeadline(time.Now().Add(wakeTimeout)); err != nil {
			conn.Close()
			return err
		}
		if err := relayWake(conn, config.packet, udp); err != nil {
			log.Printf("Wake relay error: %v", err)
		}
	}
}
