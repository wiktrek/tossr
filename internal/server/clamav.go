package server

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

var infected = errors.New("malware detected")

func (a *App) scanPublic(addr string, up *uploadRow) error {
	blob, err := a.masterKey.Open(a.tmpPath(up.ID), up.Size)
	if err != nil {
		return err
	}
	defer blob.Close()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err == nil {
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Minute))
		err = scanStream(conn, blob)
	}
	if errors.Is(err, infected) {
		if _, err := a.db.Exec("DELETE FROM uploads WHERE id=?", up.ID); err != nil {
			return err
		}
		os.Remove(a.tmpPath(up.ID))
		return errf(422, "Malware detected")
	}
	if err != nil {
		return errf(503, "Upload scan failed")
	}
	return nil
}

func scanStream(conn io.ReadWriter, src io.Reader) error {
	if _, err := io.WriteString(conn, "zINSTREAM\x00"); err != nil {
		return err
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if e := binary.Write(conn, binary.BigEndian, uint32(n)); e != nil {
				return e
			}
			if _, e := conn.Write(buf[:n]); e != nil {
				return e
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := binary.Write(conn, binary.BigEndian, uint32(0)); err != nil {
		return err
	}
	reply, err := bufio.NewReader(conn).ReadSlice(0)
	if err != nil {
		return err
	}
	if strings.HasSuffix(string(reply), " FOUND\x00") {
		return infected
	}
	if string(reply) != "stream: OK\x00" {
		return errors.New("unexpected clamd response")
	}
	return nil
}
