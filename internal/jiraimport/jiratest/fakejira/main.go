// Command fakejira serves the jiratest fixtures as a Jira site, for trying the import wizard
// locally and for the wizard's end-to-end test:
//
//	go run ./internal/jiraimport/jiratest/fakejira -addr 127.0.0.1:8599 -flavor cloud
//
// Point the wizard at http://127.0.0.1:8599 with the printed credentials. The server must be
// allowed to call private addresses (WFM_OUTBOUND_ALLOWED_HOSTS=127.0.0.1, or
// WFM_WEBHOOK_ALLOW_PRIVATE=true in development).
//
// -url sets the address the site reports (its base URL and attachment links) when that differs
// from the listen address, as in the k3d cluster of the CI e2e job (deploy/k3d/fakejira):
//
//	fakejira -addr :8599 -url http://fakejira.fakejira.svc:8599
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/workflowproj/workflow/internal/jiraimport/jiratest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8599", "listen address")
	url := flag.String("url", "", "the site's address as the importer reaches it (default http://<addr>)")
	flavor := flag.String("flavor", "cloud", "cloud or datacenter")
	flag.Parse()
	base := strings.TrimRight(*url, "/")
	if base == "" {
		base = "http://" + *addr
	}
	var site *jiratest.Site
	switch *flavor {
	case "cloud":
		site = jiratest.NewCloud(time.Now().AddDate(0, 0, -20))
		// The screen recording the tests declare but never download (it is over their limit).
		site.Content["40002"] = make([]byte, 3<<20)
		fmt.Printf("Jira Cloud at %s\n  email: %s\n  token: %s\n", base, site.Email, site.Token)
	case "datacenter":
		site = jiratest.NewDataCenter(time.Now().AddDate(0, 0, -30))
		fmt.Printf("Jira Data Center at %s\n  personal access token: %s\n", base, site.Token)
	default:
		log.Fatalf("unknown flavor %q", *flavor)
	}
	srv := &http.Server{Addr: *addr, Handler: site.Handler(base), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
