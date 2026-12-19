// This test-only executable speaks the managed event protocol. It starts no
// JVM and never opens a debug bridge. Only the parent test can request exit.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func main() {
	args := os.Args[1:]
	dir := os.Getenv("MPACK_TEST_SESSION_DIR")
	i := slices.Index(args, "--dir")
	if len(args) == 0 || dir == "" || i < 0 || i+1 >= len(args) || args[i+1] != dir {
		os.Exit(2)
	}
	if args[0] == "install" {
		install(dir, args)
		return
	}
	if args[0] != "launch" || !slices.Contains(args, "--wait") {
		os.Exit(2)
	}
	mode := "normal"
	if slices.Contains(args, "--ai-debug") {
		mode = "debug"
	}
	fmt.Printf(`{"type":"result","success":true,"data":{"pid":%d,"managed":true}}`+"\n", os.Getpid())
	fmt.Printf(`{"type":"log","stream":"stdout","line":"fixture-ready-%s"}`+"\n", mode)
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		if _, err := os.Stat(filepath.Join(dir, "close-"+mode)); err == nil {
			fmt.Println(`{"type":"exit","code":0}`)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	os.Exit(3)
}

func install(dir string, args []string) {
	for key, value := range map[string]string{"--mc": "1.21.1", "--loader": "neoforge", "--loader-version": "21.1.247"} {
		i := slices.Index(args, key)
		if i < 0 || i+1 >= len(args) || args[i+1] != value {
			os.Exit(2)
		}
	}
	partial := filepath.Join(dir, "download.fixture")
	b, err := os.ReadFile(partial)
	if os.IsNotExist(err) {
		if os.WriteFile(partial, []byte("partial"), 0600) != nil {
			os.Exit(2)
		}
		fmt.Println(`{"type":"result","success":false,"error":"interrupted","message":"fixture download stopped"}`)
		return
	}
	const id = "neoforge-21.1.247"
	profile := filepath.Join(dir, "versions", id)
	if err != nil || string(b) != "partial" || os.MkdirAll(profile, 0700) != nil ||
		os.WriteFile(filepath.Join(profile, id+".json"), []byte("{}"), 0600) != nil ||
		os.Rename(partial, partial+".verified") != nil {
		os.Exit(2)
	}
	fmt.Println(`{"type":"result","success":true,"data":{"version_id":"neoforge-21.1.247"}}`)
}
