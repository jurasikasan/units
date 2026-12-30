// gate-keys is gate's own code: the checker of API keys that nginx's
// auth_request asks, gate-user, the admin's commands, and the same over HTTP
// for an application's own page (/gate/api/, nginx/admin.conf).
//
//	gate-keys serve [--listen :9092] [--authelia 127.0.0.1:9091] [--data /data] [-- command…]
//	gate-keys user …   what `gate-user …` runs; see usage below
//
// serve with a command runs it as its child (Authelia, in the image) and
// lives as long as it does: one container, and if either stops, both do.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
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

	"github.com/jurasikasan/units/gate/internal/accounts"
	"github.com/jurasikasan/units/gate/internal/admin"
	"github.com/jurasikasan/units/gate/internal/keys"
	"github.com/jurasikasan/units/gate/internal/leftovers"
)

const dataDir = "/data"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "serve":
		os.Exit(serve(args))
	case "user":
		err = user(args)
	default:
		usage()
	}
	if err != nil {
		var u usageError
		if errors.As(err, &u) {
			usage()
		}
		fmt.Fprintf(os.Stderr, "gate-user: %v\n", err)
		var refused *keys.Error
		if errors.As(err, &refused) && refused.Kind == keys.Invalid {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

type usageError struct{}

func (usageError) Error() string { return "usage" }

func usage() {
	fmt.Fprintln(os.Stderr, `usage: gate-user add <name> [email] [display name] < password
       gate-user remove <name>
       gate-user list
       gate-user key add <account> <name> [--days N]
       gate-user key list [<account>]
       gate-user key remove <account> <name>
A name is lowercase letters, digits, '.', '_', '+', '-', or an address: then
the email may be left out, it is the name. list gives name, email and display
name, one account a line. A key is printed once and kept only as its hash; it
ends in N days, 90 unless said. Removing an account revokes its keys.`)
	os.Exit(2)
}

func book(data string) accounts.Book {
	return accounts.Book{Dir: data, Clear: leftovers.Stores{
		DB:         filepath.Join(data, "db.sqlite3"),
		Redis:      net.JoinHostPort(os.Getenv("GATE_REDIS_HOST"), "6379"),
		SecretFile: "/secrets/session",
	}.Clear}
}

// user is gate-user.
func user(args []string) error {
	if len(args) == 0 {
		return usageError{}
	}
	switch args[0] {
	case "add":
		return addAccount(args[1:])
	case "remove":
		return removeAccount(args[1:])
	case "list":
		return listAccounts(args[1:])
	case "key":
		if len(args) < 2 {
			return usageError{}
		}
		switch args[1] {
		case "add":
			return addKey(args[2:])
		case "remove":
			return removeKey(args[2:])
		case "list":
			return listKeys(args[2:])
		}
	}
	return usageError{}
}

// add <name> [email] [display name], the password on stdin.
func addAccount(args []string) error {
	if len(args) < 1 || len(args) > 3 {
		return usageError{}
	}
	name, rest := args[0], args[1:]
	email, display := "", ""
	if len(rest) > 0 && strings.Contains(rest[0], "@") {
		email, rest = rest[0], rest[1:]
	}
	if len(rest) > 0 {
		display, rest = rest[0], rest[1:]
	}
	if len(rest) > 0 {
		return usageError{}
	}
	a, err := accounts.New(name, email, display)
	if err != nil {
		return err
	}
	if err := book(dataDir).Free(a); err != nil {
		return err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	password := strings.TrimSuffix(line, "\n")
	if password == "" {
		return keys.Errorf(keys.Invalid, "no password on stdin")
	}
	if err := book(dataDir).Add(a, password); err != nil {
		return err
	}
	fmt.Printf("gate-user: %s added\n", a.Name)
	return nil
}

func removeAccount(args []string) error {
	if len(args) != 1 {
		return usageError{}
	}
	name := strings.ToLower(args[0])
	n, err := book(dataDir).Remove(name)
	if err != nil {
		return err
	}
	fmt.Printf("gate-user: %s removed\n", name)
	if n > 0 {
		fmt.Fprintf(os.Stderr, "gate-user: %d key(s) of %s removed\n", n, name)
	}
	return nil
}

func listAccounts(args []string) error {
	if len(args) != 0 {
		return usageError{}
	}
	as, err := book(dataDir).List()
	if err != nil {
		return err
	}
	for _, a := range as {
		fmt.Printf("%s\t%s\t%s\n", a.Name, a.Email, a.DisplayName)
	}
	return nil
}

func addKey(args []string) error {
	days := float64(accounts.DefaultDays)
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		v, isDays := strings.CutPrefix(a, "--days=")
		if a == "--days" && i+1 < len(args) {
			i++
			v, isDays = args[i], true
		}
		switch {
		case isDays:
			d, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return keys.Errorf(keys.Invalid, "--days takes a number above 0, not %q", v)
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
	key, kept, err := book(dataDir).AddKey(pos[0], pos[1], days)
	if err != nil {
		return err
	}
	fmt.Println(key)
	fmt.Fprintf(os.Stderr, "gate-user: key %s for %s, until %s; shown this once, kept only as its hash\n",
		kept.Name, kept.Account, kept.Ends.Format(time.RFC3339))
	return nil
}

func listKeys(args []string) error {
	if len(args) > 1 {
		return usageError{}
	}
	ks, err := book(dataDir).Keys().Load()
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

func removeKey(args []string) error {
	if len(args) != 2 {
		return usageError{}
	}
	account, name := strings.ToLower(args[0]), args[1]
	if err := book(dataDir).Keys().Remove(account, name); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "gate-user: key %s of %s removed\n", name, account)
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
	door := admin.New(book(*data), "http://"+*authelia, os.Getenv("GATE_URL"), os.Getenv("GATE_ADMINS"))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, admin.Path) {
			door.ServeHTTP(w, r)
			return
		}
		checker.ServeHTTP(w, r)
	})
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Printf("gate-keys: %v", err)
		return 1
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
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
