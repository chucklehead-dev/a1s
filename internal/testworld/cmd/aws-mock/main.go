package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func main() {
	var scenarioPath, callsPath, portFile, host string
	var port int
	flag.StringVar(&scenarioPath, "scenario", "", "scenario.json path")
	flag.StringVar(&callsPath, "calls", "", "JSONL call log path")
	flag.StringVar(&portFile, "port-file", "", "write base URL metadata to this JSON file")
	flag.StringVar(&host, "host", "127.0.0.1", "listen host")
	flag.IntVar(&port, "port", 0, "listen port")
	flag.Parse()

	if scenarioPath == "" {
		fmt.Fprintln(os.Stderr, "--scenario is required")
		os.Exit(2)
	}
	world, err := testworld.LoadWorld(scenarioPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load scenario: %v\n", err)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen: %v\n", err)
		os.Exit(1)
	}
	addr := ln.Addr().(*net.TCPAddr)
	baseURL := fmt.Sprintf("http://%s:%d", host, addr.Port)
	if portFile != "" {
		f, err := os.Create(portFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "write port file: %v\n", err)
			os.Exit(1)
		}
		_ = json.NewEncoder(f).Encode(map[string]any{"baseUrl": baseURL, "host": host, "port": addr.Port})
		_ = f.Close()
	}
	server := &http.Server{Handler: testworld.NewMockHandler(world, callsPath)}
	if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		os.Exit(1)
	}
}
