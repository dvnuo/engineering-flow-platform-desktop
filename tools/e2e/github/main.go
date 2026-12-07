// Command github serves a stand-in GitHub (internal/demo/fakegithub) on two local
// ports, to try a release from end to end without the real one: the build
// publishes to it (tools/release publish, with GITHUB_API_URL set to the API's
// address), and a Portal pulls from it (APPS_GITHUB_API_URL).
//
//	go run ./tools/e2e/github <api port> <files port> <token>
//
// It keeps the releases in memory and stops when it is killed.
package main

import (
	"fmt"
	"net"
	"net/http"
	"os"

	"engineering-flow-platform-spark/internal/demo/fakegithub"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: github <api port> <files port> <token>")
		os.Exit(2)
	}
	github := fakegithub.New(os.Args[3])
	api, err := net.Listen("tcp", "127.0.0.1:"+os.Args[1])
	if err == nil {
		var files net.Listener
		if files, err = net.Listen("tcp", "127.0.0.1:"+os.Args[2]); err == nil {
			github.APIURL, github.FilesURL = "http://"+api.Addr().String(), "http://"+files.Addr().String()
			go func() { _ = http.Serve(files, github.Files()) }()
			fmt.Printf("api %s\nfiles %s\n", github.APIURL, github.FilesURL)
			err = http.Serve(api, github.API())
		}
	}
	fmt.Fprintln(os.Stderr, "github:", err)
	os.Exit(1)
}
