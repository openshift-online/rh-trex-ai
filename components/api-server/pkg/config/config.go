package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
)

var projectRootDir string

func SetProjectRootDir(dir string) { projectRootDir = dir }

type ApplicationConfig struct {
	Server         *ServerConfig         `json:"server"`
	GRPC           *GRPCConfig           `json:"grpc"`
	Auth           *AuthConfig           `json:"auth"`
	TLS            *TLSConfig            `json:"tls"`
	Metrics        *MetricsConfig        `json:"metrics"`
	HealthCheck    *HealthCheckConfig    `json:"health_check"`
	Database       *DatabaseConfig       `json:"database"`
	Logging        *LoggingConfig        `json:"logging"`
	Audit          *AuditConfig          `json:"audit"`
	EventRetention *EventRetentionConfig `json:"event_retention"`
}

func NewApplicationConfig() *ApplicationConfig {
	return &ApplicationConfig{
		Server:         NewServerConfig(),
		GRPC:           NewGRPCConfig(),
		Auth:           NewAuthConfig(),
		TLS:            NewTLSConfig(),
		Metrics:        NewMetricsConfig(),
		HealthCheck:    NewHealthCheckConfig(),
		Database:       NewDatabaseConfig(),
		Logging:        NewLoggingConfig(),
		Audit:          NewAuditConfig(),
		EventRetention: NewEventRetentionConfig(),
	}
}

func (c *ApplicationConfig) GetAuthConfig() *AuthConfig {
	return c.Auth
}

func (c *ApplicationConfig) AddFlags(flagset *pflag.FlagSet) {
	flagset.AddGoFlagSet(flag.CommandLine)
	c.Server.AddFlags(flagset)
	c.GRPC.AddFlags(flagset)
	c.Auth.AddFlags(flagset)
	c.TLS.AddFlags(flagset, "")
	c.Metrics.AddFlags(flagset)
	c.HealthCheck.AddFlags(flagset)
	c.Database.AddFlags(flagset)
	c.Logging.AddFlags(flagset)
	if c.Audit == nil {
		// Programs that build ApplicationConfig as a literal predate audit.
		c.Audit = NewAuditConfig()
	}
	c.Audit.AddFlags(flagset)
	if c.EventRetention == nil {
		// Same as Audit: older literals do not set this section.
		c.EventRetention = NewEventRetentionConfig()
	}
	c.EventRetention.AddFlags(flagset)
}

func (c *ApplicationConfig) ReadFiles() []string {
	if c.Audit == nil {
		c.Audit = NewAuditConfig()
	}
	readFiles := []struct {
		f    func() error
		name string
	}{
		{c.Server.ReadFiles, "Server"},
		{c.GRPC.ReadFiles, "GRPC"},
		{c.Auth.ReadFiles, "Auth"},
		{c.TLS.ReadFiles, "TLS"},
		{c.Database.ReadFiles, "Database"},
		{c.Metrics.ReadFiles, "Metrics"},
		{c.HealthCheck.ReadFiles, "HealthCheck"},
		{c.Audit.ReadFiles, "Audit"},
	}
	var messages []string
	for _, rf := range readFiles {
		if err := rf.f(); err != nil {
			msg := fmt.Sprintf("%s %s", rf.name, err.Error())
			messages = append(messages, msg)
		}
	}
	return messages
}

// Validate runs every sub-configuration's Validate after flags and files have
// been read and returns one message per failure, mirroring ReadFiles, so the
// caller can report every problem at once instead of the first one. An empty
// result means the configuration is consistent.
func (c *ApplicationConfig) Validate() []string {
	if c.Audit == nil {
		c.Audit = NewAuditConfig()
	}
	if c.EventRetention == nil {
		c.EventRetention = NewEventRetentionConfig()
	}
	validators := []struct {
		f    func() error
		name string
	}{
		{c.GRPC.Validate, "GRPC"},
		{c.Auth.Validate, "Auth"},
		{c.TLS.Validate, "TLS"},
		{c.Database.Validate, "Database"},
		{c.Audit.Validate, "Audit"},
		{c.EventRetention.Validate, "EventRetention"},
	}
	var messages []string
	for _, v := range validators {
		if err := v.f(); err != nil {
			messages = append(messages, fmt.Sprintf("%s %s", v.name, err.Error()))
		}
	}
	return messages
}

// Read the contents of file into integer value
func readFileValueInt(file string, val *int) error {
	fileContents, err := ReadFile(file)
	if err != nil {
		return err
	}

	*val, err = strconv.Atoi(fileContents)
	return err
}

// Read the contents of file into string value
func readFileValueString(file string, val *string) error {
	fileContents, err := ReadFile(file)
	if err != nil {
		return err
	}

	*val = strings.TrimSuffix(fileContents, "\n")
	return err
}

// Read the contents of file into boolean value
func readFileValueBool(file string, val *bool) error {
	fileContents, err := ReadFile(file)
	if err != nil {
		return err
	}

	*val, err = strconv.ParseBool(fileContents)
	return err
}

func ReadFile(file string) (string, error) {
	// If the value is in quotes, unquote it
	unquotedFile, err := strconv.Unquote(file)
	if err != nil {
		// values without quotes will raise an error, ignore it.
		unquotedFile = file
	}

	// If no file is provided, leave val unchanged.
	if unquotedFile == "" {
		return "", nil
	}

	// Ensure the absolute file path is used
	absFilePath := unquotedFile
	if !filepath.IsAbs(unquotedFile) {
		absFilePath = filepath.Join(GetProjectRootDir(), unquotedFile)
	}

	// Read the file
	buf, err := os.ReadFile(absFilePath)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

func GetProjectRootDir() string {
	if projectRootDir != "" {
		return projectRootDir
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return cwd
}
