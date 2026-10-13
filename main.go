package main

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
	"github.com/nxxhx/telehunting-go/cmd"
)

func main() {
	if err := loadDotEnv(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(cmd.Execute(os.Args[1:], os.Stdout, os.Stderr, nil))
}

func loadDotEnv() error {
	err := godotenv.Load()
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	return err
}
