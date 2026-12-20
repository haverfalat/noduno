package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/term"

	"noduno/internal/api"
	"noduno/internal/protocol"
)

func main() {
	admin := flag.String("create-admin", "", "create an administrator and exit")
	flag.Parse()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("Set DATABASE_URL")
	}
	db, err := api.Open(dsn)
	if err != nil {
		log.Fatal("Invalid DATABASE_URL")
	}
	if err = db.Exec(api.Schema).Error; err != nil {
		log.Fatal(err)
	}
	if *admin != "" {
		fmt.Print("New password (12-72 bytes): ")
		password, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			log.Fatal(err)
		}
		if err = api.CreateUser(db, protocol.Login{Username: *admin, Password: string(password)}, true); err != nil {
			log.Fatal(err)
		}
		return
	}
	address := os.Getenv("NODUNO_LISTEN")
	if address == "" {
		address = "127.0.0.1:8787"
	}
	webDir := os.Getenv("NODUNO_WEB_DIR")
	if webDir != "" {
		if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
			log.Fatalf("NODUNO_WEB_DIR: %v", err)
		}
	}
	log.Fatal(api.NewWithWebAdmin(db, webDir).Listen(address))
}
