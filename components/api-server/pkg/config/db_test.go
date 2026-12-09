package config

import (
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

func TestDatabaseConfigPoolDefaults(t *testing.T) {
	RegisterTestingT(t)

	c := NewDatabaseConfig()
	Expect(c.MaxOpenConnections).To(Equal(50))
	Expect(c.MaxIdleConnections).To(Equal(10))
	Expect(c.ConnMaxIdleTime).To(Equal(5 * time.Minute))
	Expect(c.ConnMaxLifetime).To(Equal(30 * time.Minute))
	Expect(c.Validate()).To(Succeed())
}

func TestDatabaseConfigPoolFlags(t *testing.T) {
	RegisterTestingT(t)

	c := NewDatabaseConfig()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	c.AddFlags(fs)
	Expect(fs.Parse([]string{
		"--db-max-idle-connections=0",
		"--db-conn-max-idle-time=90s",
		"--db-conn-max-lifetime=1h",
	})).To(Succeed())

	Expect(c.MaxIdleConnections).To(Equal(0))
	Expect(c.ConnMaxIdleTime).To(Equal(90 * time.Second))
	Expect(c.ConnMaxLifetime).To(Equal(time.Hour))
	Expect(c.Validate()).To(Succeed(), "0 means none or no limit, which is allowed")
}

func TestDatabaseConfigRejectsNegativePoolSettings(t *testing.T) {
	cases := []struct {
		flag  string
		field string
	}{
		{"--db-max-idle-connections=-1", "db-max-idle-connections"},
		{"--db-conn-max-idle-time=-1s", "db-conn-max-idle-time"},
		{"--db-conn-max-lifetime=-1m", "db-conn-max-lifetime"},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			RegisterTestingT(t)

			c := NewDatabaseConfig()
			fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
			c.AddFlags(fs)
			Expect(fs.Parse([]string{tc.flag})).To(Succeed())

			err := c.Validate()
			Expect(err).To(HaveOccurred())
			var cfgErr *ConfigValidationError
			Expect(err).To(BeAssignableToTypeOf(cfgErr))
			Expect(err.(*ConfigValidationError).Field).To(Equal(tc.field))
		})
	}
}

func TestApplicationConfigValidateIncludesDatabase(t *testing.T) {
	RegisterTestingT(t)

	cfg := NewApplicationConfig()
	cfg.Database.MaxIdleConnections = -1
	messages := cfg.Validate()
	Expect(messages).To(HaveLen(1))
	Expect(messages[0]).To(HavePrefix("Database configuration error for db-max-idle-connections"))
}
