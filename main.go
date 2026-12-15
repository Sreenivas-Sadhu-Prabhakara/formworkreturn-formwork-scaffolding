// Command formworkreturn-formwork-scaffolding is a hire register for a
// formwork and scaffolding rental business: plywood, props, cuplock verticals
// and ledgers, spans and jacks going out to sites, coming back in part, coming
// back damaged, moving between sites — and not coming back at all.
//
// It exists because the loss surfaces at the year-end count, long after
// anybody can say which site it went to. The register is append-only, every
// balance is derived by replaying it, and the quantities reconcile at all
// times: what was issued equals what came back, plus what was damaged, plus
// what is still out.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file, with the photographs taken at issue in one folder
// beside it. It makes no outbound network connection of any kind: there is no
// telemetry, no update check and no account.
//
// Two things it deliberately does not do. It asserts no tax rate and no SAC
// code: those are the dealer's to enter from the current rules, and until they
// confirm them every bill it produces is stamped DRAFT. And it invents no
// shortage penalty: a shortage rate is a term of the dealer's own hire
// agreement, and where none has been recorded the tool reports the shortage
// without a figure rather than making one up.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./formworkreturn-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("formworkreturn: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	photos := OpenPhotoStore(store.Path())

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, photos, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("FormworkReturn — formwork and scaffolding hire register")
	out.Printf("  open       http://%s", listener.Addr().String())
	out.Printf("  data file  %s", store.Path())
	out.Printf("  photos     %s", photos.Dir())
	out.Printf("  offline    nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
