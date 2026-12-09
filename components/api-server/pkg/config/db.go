package config

import (
	"fmt"
	"time"

	"github.com/spf13/pflag"
)

type DatabaseConfig struct {
	Dialect            string `json:"dialect"`
	SSLMode            string `json:"sslmode"`
	Debug              bool   `json:"debug"`
	MaxOpenConnections int    `json:"max_connections"`
	// MaxIdleConnections is how many unused connections the pool keeps open
	// for reuse. 0 keeps none. database/sql keeps only 2 when it is never set,
	// so a burst above 2 closes and redials connections.
	MaxIdleConnections int `json:"max_idle_connections"`
	// ConnMaxIdleTime closes a connection that stayed unused this long.
	// 0 means no limit.
	ConnMaxIdleTime time.Duration `json:"conn_max_idle_time"`
	// ConnMaxLifetime closes a connection this long after it was opened, at
	// its next return to the pool. 0 means no limit.
	ConnMaxLifetime time.Duration `json:"conn_max_lifetime"`

	Host     string `json:"host"`
	Port     int    `json:"port"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`

	HostFile     string `json:"host_file"`
	PortFile     string `json:"port_file"`
	NameFile     string `json:"name_file"`
	UsernameFile string `json:"username_file"`
	PasswordFile string `json:"password_file"`
	RootCertFile string `json:"certificate_file"`
}

func NewDatabaseConfig() *DatabaseConfig {
	return &DatabaseConfig{
		Dialect:            "postgres",
		SSLMode:            "disable",
		Debug:              false,
		MaxOpenConnections: 50,
		MaxIdleConnections: 10,
		ConnMaxIdleTime:    5 * time.Minute,
		ConnMaxLifetime:    30 * time.Minute,

		HostFile:     "secrets/db.host",
		PortFile:     "secrets/db.port",
		NameFile:     "secrets/db.name",
		UsernameFile: "secrets/db.user",
		PasswordFile: "secrets/db.password",
		RootCertFile: "secrets/db.rootcert",
	}
}

func (c *DatabaseConfig) AddFlags(fs *pflag.FlagSet) {
	fs.StringVar(&c.HostFile, "db-host-file", c.HostFile, "Database host string file")
	fs.StringVar(&c.PortFile, "db-port-file", c.PortFile, "Database port file")
	fs.StringVar(&c.UsernameFile, "db-user-file", c.UsernameFile, "Database username file")
	fs.StringVar(&c.PasswordFile, "db-password-file", c.PasswordFile, "Database password file")
	fs.StringVar(&c.NameFile, "db-name-file", c.NameFile, "Database name file")
	fs.StringVar(&c.RootCertFile, "db-rootcert", c.RootCertFile, "Database root certificate file")
	fs.StringVar(&c.SSLMode, "db-sslmode", c.SSLMode, "Database ssl mode (disable | require | verify-ca | verify-full)")
	fs.BoolVar(&c.Debug, "enable-db-debug", c.Debug, " framework's debug mode")
	fs.IntVar(&c.MaxOpenConnections, "db-max-open-connections", c.MaxOpenConnections, "Maximum open DB connections for this instance")
	fs.IntVar(&c.MaxIdleConnections, "db-max-idle-connections", c.MaxIdleConnections, "Maximum idle DB connections kept for reuse (0 keeps none; capped at --db-max-open-connections)")
	fs.DurationVar(&c.ConnMaxIdleTime, "db-conn-max-idle-time", c.ConnMaxIdleTime, "Close a DB connection after it stays idle this long (0 means no limit)")
	fs.DurationVar(&c.ConnMaxLifetime, "db-conn-max-lifetime", c.ConnMaxLifetime, "Close a DB connection this long after it was opened (0 means no limit)")
}

// Validate rejects negative connection pool settings. database/sql would
// silently treat them as "none" or "no limit", which hides a typo.
func (c *DatabaseConfig) Validate() error {
	switch {
	case c.MaxIdleConnections < 0:
		return &ConfigValidationError{Field: "db-max-idle-connections", Message: fmt.Sprintf("must not be negative, got %d", c.MaxIdleConnections)}
	case c.ConnMaxIdleTime < 0:
		return &ConfigValidationError{Field: "db-conn-max-idle-time", Message: fmt.Sprintf("must not be negative, got %s", c.ConnMaxIdleTime)}
	case c.ConnMaxLifetime < 0:
		return &ConfigValidationError{Field: "db-conn-max-lifetime", Message: fmt.Sprintf("must not be negative, got %s", c.ConnMaxLifetime)}
	}
	return nil
}

func (c *DatabaseConfig) ReadFiles() error {
	err := readFileValueString(c.HostFile, &c.Host)
	if err != nil {
		return err
	}

	err = readFileValueInt(c.PortFile, &c.Port)
	if err != nil {
		return err
	}

	err = readFileValueString(c.UsernameFile, &c.Username)
	if err != nil {
		return err
	}

	err = readFileValueString(c.PasswordFile, &c.Password)
	if err != nil {
		return err
	}

	err = readFileValueString(c.NameFile, &c.Name)
	return err
}

func (c *DatabaseConfig) ConnectionString(withSSL bool) string {
	return c.ConnectionStringWithName(c.Name, withSSL)
}

func (c *DatabaseConfig) ConnectionStringWithName(name string, withSSL bool) string {
	var cmd string
	if withSSL {
		cmd = fmt.Sprintf(
			"host=%s port=%d user=%s password='%s' dbname=%s sslmode=%s sslrootcert=%s",
			c.Host, c.Port, c.Username, c.Password, name, c.SSLMode, c.RootCertFile,
		)
	} else {
		cmd = fmt.Sprintf(
			"host=%s port=%d user=%s password='%s' dbname=%s sslmode=disable",
			c.Host, c.Port, c.Username, c.Password, name,
		)
	}

	return cmd
}

func (c *DatabaseConfig) LogSafeConnectionString(withSSL bool) string {
	return c.LogSafeConnectionStringWithName(c.Name, withSSL)
}

func (c *DatabaseConfig) LogSafeConnectionStringWithName(name string, withSSL bool) string {
	if withSSL {
		return fmt.Sprintf(
			"host=%s port=%d user=%s password='<REDACTED>' dbname=%s sslmode=%s sslrootcert='<REDACTED>'",
			c.Host, c.Port, c.Username, name, c.SSLMode,
		)
	} else {
		return fmt.Sprintf(
			"host=%s port=%d user=%s password='<REDACTED>' dbname=%s",
			c.Host, c.Port, c.Username, name,
		)
	}
}
