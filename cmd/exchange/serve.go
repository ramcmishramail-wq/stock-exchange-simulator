package main

import (
	"compress/gzip"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"strings"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/web"
)

// create opens a journal file. The returned function finishes the file.
func create(path string, cfg sim.Config) (*journal.Writer, func() error, error) {
	if path == "" {
		return nil, func() error { return nil }, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasSuffix(path, ".gz") {
		return journal.NewWriter(f, cfg.Venue().Engine), f.Close, nil
	}
	z := gzip.NewWriter(f)
	return journal.NewWriter(z, cfg.Venue().Engine), func() error { return errors.Join(z.Close(), f.Close()) }, nil
}

func serve(args []string, out io.Writer) (err error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	market := marketFlags(fs)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on; there is no login, so keep it local")
	path := fs.String("journal", "", "record every order to this file (compressed if it ends in .gz)")
	if err := parse(fs, args, false); err != nil {
		return err
	}
	cfg, err := market()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	j, finish, err := create(*path, cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, finish()) }()

	return web.Serve(ln, live.New(cfg, j), out)
}
