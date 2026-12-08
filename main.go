package main

import (
	"log"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"irengrouter/gateway/bootstrap"
)

func main() {
	options, err := bootstrap.Options(config.ReadEnv(config.Root()))
	if err != nil {
		log.Fatal(err)
	}
	laravel.Run(options)
}
