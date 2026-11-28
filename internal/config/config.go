// Package config loads forage settings from a YAML file and the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// PasswordEnv is the environment variable holding the FreshRSS API password.
const PasswordEnv = "FORAGE_FRESHRSS_PASSWORD"

// Config holds all runtime settings.
type Config struct {
	FreshRSS FreshRSS `yaml:"freshrss"`
	Database string   `yaml:"database"`
}

// FreshRSS holds the FreshRSS connection settings.
type FreshRSS struct {
	URL      string `yaml:"url"`
	User     string `yaml:"user"`
	Password string `yaml:"-"`
}

// Load reads the YAML file at path and the password from the environment.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	cfg.FreshRSS.URL = strings.TrimRight(cfg.FreshRSS.URL, "/")
	cfg.FreshRSS.Password = os.Getenv(PasswordEnv)

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	var errs []error
	if c.FreshRSS.URL == "" {
		errs = append(errs, errors.New("freshrss.url is required"))
	}
	if c.FreshRSS.User == "" {
		errs = append(errs, errors.New("freshrss.user is required"))
	}
	if c.FreshRSS.Password == "" {
		errs = append(errs, fmt.Errorf("%s is not set", PasswordEnv))
	}
	if c.Database == "" {
		errs = append(errs, errors.New("database is required"))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return nil
}
