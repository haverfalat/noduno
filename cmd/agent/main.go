package main

import "noduno/internal/agent"

var cfgServer, cfgToken, cfgVersion string

func main() {
	agent.Run(agent.BuildConfig{
		Server:  cfgServer,
		Token:   cfgToken,
		Version: cfgVersion,
	})
}
