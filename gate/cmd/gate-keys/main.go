// gate-keys is gate's API keys: the checker nginx's auth_request asks, and
// the admin's commands behind `gate-user key`.
//
//	gate-keys serve [--listen :9092] [--authelia 127.0.0.1:9091] [--data /data] [-- command…]
//	gate-keys add <account> <name> [--days N]   prints the key, once
//	gate-keys list [<account>]                  account, name, made, ends; never the key
//	gate-keys remove <account> <name>           revokes that key
//	gate-keys drop <account>                    revokes all of an account's keys
//
// serve with a command runs it as its child (Authelia, in the image) and
// lives as long as it does: one container, and if either stops, both do.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jurasikasan/units/gate/internal/keys"
)

const (
	dataDir     = "/data"
	defaultDays = 90
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "serve":
		os.Exit(serve(args))
	case "add":
		err = add(args)
	case "list":
		err = list(args)
	case "remove":
		err = remove(args)
	case "drop":
		err = drop(args)
	default:
		usage()
	}
	if err != nil {
		var u usageError
		if errors.As(err, &u) {
			usage()
		}
		fmt.Fprintf(os.Stderr, "gate-user: %v\n", err)
		os.Exit(1)
	}
}

type usageError struct{}

func (usageError) Error() string { return "usage" }

func usage() {
	fmt.Fprintln(os.Stderr, `usage: gate-user key add <account> <name> [--days N]
       gate-user key list [<account>]
       gate-user key remove <account> <name>`)
	os.Exit(2)
}

func store() keys.Store { return keys.Store{Path: filepath.Join(dataDir, "keys.json")} }

func add(args []string) error {
	days := float64(defaultDays)
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--days" && i+1 < len(args):
			d, err := strconv.ParseFloat(args[i+1], 64)
			if err != nil || d <= 0 {
				return fmt.Errorf("--days takes a number above 0, not %q", args[i+1])
			}
			days, i = d, i+1
		case strings.HasPrefix(a, "--days="):
			d, err := strconv.ParseFloat(strings.TrimPrefix(a, "--days="), 64)
			if err != nil || d <= 0 {
				return fmt.Errorf("--days takes a number above 0, not %q", a)
			}
			days = d
		case strings.HasPrefix(a, "-"):
			return usageError{}
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		return usageError{}
	}
	account, name := strings.ToLower(pos[0]), pos[1]
	users, err := keys.LoadUsers(filepath.Join(dataDir, "users.yml"))
	if err != nil {
		return err
	}
	if _, ok := users[account]; !ok {
		return fmt.Errorf("no account %s", account)
	}
	life := time.Duration(days * float64(24*time.Hour))
	key, err := store().Add(account, name, time.Now(), life)
	if err != nil {
		return err
	}
	fmt.Println(key)
	fmt.Fprintf(os.Stderr, "gate-user: key %s for %s, until %s; shown this once, kept only as its hash\n",
		name, account, time.Now().Add(life).UTC().Format(time.RFC3339))
	return nil
}

func list(args []string) error {
	if len(args) > 1 {
		return usageError{}
	}
	ks, err := store().Load()
	if err != nil {
		return err
	}
	for _, k := range ks {
		if len(args) == 1 && k.Account != strings.ToLower(args[0]) {
			continue
		}
		fmt.Printf("%s\t%s\t%s\t%s\n", k.Account, k.Name, k.Made.UTC().Format(time.RFC3339), k.Ends.UTC().Format(time.RFC3339))
	}
	return nil
}

func remove(args []string) error {
	if len(args) != 2 {
		return usageError{}
	}
	account, name := strings.ToLower(args[0]), args[1]
	if err := store().Remove(account, name); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "gate-user: key %s of %s removed\n", name, account)
	return nil
}

func drop(args []string) error {
	if len(args) != 1 {
		return usageError{}
	}
	account := strings.ToLower(args[0])
	n, err := store().Drop(account)
	if err != nil {
		return err
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "gate-user: %d key(s) of %s removed\n", n, account)
	}
	return nil
}

func serve(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", ":9092", "where nginx's auth_request asks")
	authelia := fs.String("authelia", "127.0.0.1:9091", "Authelia, for everything not one of our keys")
	data := fs.String("data", dataDir, "where users.yml and keys.json are")
	_ = fs.Parse(args)
	child := fs.Args()

	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = *authelia
			pr.Out.Host = pr.In.Host
			// Rewrite drops these; Authelia is to see them as nginx sent them.
			for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = v
				}
			}
		},
	}
	checker := &keys.Checker{
		Keys:  filepath.Join(*data, "keys.json"),
		Users: filepath.Join(*data, "users.yml"),
		Next:  proxy,
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Printf("gate-keys: %v", err)
		return 1
	}
	srv := &http.Server{Handler: checker, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Printf("gate-keys: asking on %s, Authelia at %s", *listen, *authelia)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT)
	if len(child) == 0 {
		select {
		case <-sigs:
			return 0
		case err := <-served:
			log.Printf("gate-keys: %v", err)
			return 1
		}
	}

	cmd := exec.Command(child[0], child[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		log.Printf("gate-keys: %v", err)
		return 1
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for {
		select {
		case s := <-sigs:
			_ = cmd.Process.Signal(s)
		case err := <-exited:
			var ee *exec.ExitError
			if errors.As(err, &ee) && ee.ExitCode() >= 0 {
				return ee.ExitCode()
			}
			if err != nil {
				log.Printf("gate-keys: %v", err)
				return 1
			}
			return 0
		case err := <-served:
			log.Printf("gate-keys: %v; stopping %s", err, child[0])
			_ = cmd.Process.Signal(syscall.SIGTERM)
			if err := <-exited; err != nil {
				log.Printf("gate-keys: %s: %v", child[0], err)
			}
			return 1
		}
	}
}
