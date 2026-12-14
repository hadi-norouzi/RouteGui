package main

import (
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

var defaultFrontend = "../frontend/public"

func main() {
	port := flag.Int("port", 8787, "loopback port")
	writable := flag.Bool("apply", false, "enable configuration changes")
	assets := flag.String("frontend", defaultFrontend, "frontend asset directory (empty for API only)")
	stateDir := flag.String("state-dir", "/var/lib/routegui", "domain policy storage directory")
	flag.Parse()
	var files fs.FS
	if *assets != "" {
		files = os.DirFS(*assets)
		for _, name := range []string{"index.html", "style.css", "app.js"} {
			info, err := os.Stat(filepath.Join(*assets, name))
			if err != nil || !info.Mode().IsRegular() {
				log.Fatalf("Missing frontend asset %s in %s", name, *assets)
			}
		}
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(key[:])
	panel := &panel{token: token, port: listener.Addr().(*net.TCPAddr).Port, writable: *writable, assets: files, host: systemHost(), domains: domainStore{dir: *stateDir, lookup: lookupDomain}}
	if *writable {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				if err := panel.reconcileDomains(); err != nil {
					log.Printf("Domain policies: %v", err)
				}
				<-ticker.C
			}
		}()
	}
	if files != nil {
		fmt.Printf("Open http://%s/#%s\n", listener.Addr(), token)
	} else {
		fmt.Printf("API at http://%s/api/state\nBearer token: %s\n", listener.Addr(), token)
	}
	srv := &http.Server{Handler: panel, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Fatal(srv.Serve(listener))
}
