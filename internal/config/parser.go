package config

import (
	"flag"
)

func Load() (Config, error) {
	cfg := Config{}

	parseFlags(&cfg)

	return cfg, nil
}

func parseFlags(cfg *Config) {
	flag.StringVar(&cfg.Endpoint, "e", "localhost:8080", "Server endpoint")

	flag.Parse()
}
