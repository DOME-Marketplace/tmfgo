package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/goccy/go-yaml"
)

// Indicates the environment (SBX, DEV2, PRO, LCL) where the server is running.
// It is used to determine the default configuration profile if the user does not specify anything else.
type Environment string

const (
	DOME_PRO Environment = "domepro"
	DOME_PRE Environment = "domepre"
	DOME_DEV Environment = "domedev"
	LOCAL    Environment = "local"
	ISBE_PRE Environment = "isbepre"
	ISBE_DEV Environment = "isbedev"
	ISBE_PRO Environment = "isbepro"
)

const DefaultClonePeriod = 10 * time.Minute

type Config struct {

	// The environment for the default configuration profile
	Environment Environment `json:"environment,omitempty" yaml:"environment,omitempty"`

	// Information about the organization operating this server
	ServerOperatorOrganizationIdentifier string `json:"serverOperatorOrganizationIdentifier,omitempty" yaml:"serverOperatorOrganizationIdentifier,omitempty"`
	ServerOperatorDid                    string `json:"serverOperatorDid,omitempty" yaml:"serverOperatorDid,omitempty"`
	ServerOperatorName                   string `json:"serverOperatorName,omitempty" yaml:"serverOperatorName,omitempty"`
	ServerOperatorCountry                string `json:"serverOperatorCountry,omitempty" yaml:"serverOperatorCountry,omitempty"`
	ServerEmailAddress                   string `json:"serverEmailAddress,omitempty" yaml:"serverEmailAddress,omitempty"`

	// VerifierServer is the URL of the verifier server, which is used to verify the access tokens.
	VerifierServer types.BaseURL `json:"verifierServer,omitempty" yaml:"verifierServer,omitempty"`

	// Dbname is the name of the database file where the local TMForum data is stored
	// It is used to store the data in a local SQLite database, the best SQL database for this purpose.
	Dbname string `json:"dbname,omitempty" yaml:"dbname,omitempty"`

	// The power required by a caller to be considered LEAR
	LEARPower types.OnePower `json:"learPower" yaml:"learPower,omitempty"`

	// The powers required by a caller to be able to create, update and delete a product
	ProductCreatePower types.OnePower `json:"productCreatePower" yaml:"productCreatePower,omitempty"`
	ProductUpdatePower types.OnePower `json:"productUpdatePower" yaml:"productUpdatePower,omitempty"`
	ProductDeletePower types.OnePower `json:"productDeletePower" yaml:"productDeletePower,omitempty"`

	// PolicyFileName is the name of the file where the user-defined policies are stored.
	// It can specify a local file or a remote URL.
	PolicyFileName string `json:"policyFileName,omitempty" yaml:"policyFileName,omitempty"`

	// Debug mode, more logs and less caching
	Debug bool `json:"debug,omitempty" yaml:"debug,omitempty"`

	// The admin token used to authenticate the superadmin
	// The admin token does not have to be based on a LEARCredential.
	// This is a special token defined in the configuration and has superadmin powers.
	AdminToken string `json:"adminToken,omitempty" yaml:"adminToken,omitempty"`

	// ClonePeriod is the period in which the reporting tool will clone the TMForum objects from the DOME instance,
	// to keep the local cache up to date.
	ClonePeriod time.Duration `json:"clonePeriod,omitempty" yaml:"clonePeriod,omitempty"`

	// Hour and minute of the day when the server will automatically restart (each day). Hour=-1 disables restart.
	RestartHour   int `json:"restartHour,omitempty" yaml:"restartHour,omitempty"`
	RestartMinute int `json:"restartMinute,omitempty" yaml:"restartMinute,omitempty"`

	// ProxyEnabled enables the TMF caching proxy functionality.
	ProxyEnabled bool `json:"proxyEnabled,omitempty" yaml:"proxyEnabled,omitempty"`

	// The domain of the remote TMForum API server when we act as proxy
	RemoteTMFServer types.BaseURL `json:"remoteTMFServer,omitempty" yaml:"remoteTMFServer,omitempty"`

	// Enable synchronization with the remote server in background
	BackgroudSync bool `json:"backgroudSync,omitempty" yaml:"backgroudSync,omitempty"`

	// The special features of the environment
	Features Features `json:"features" yaml:"features,omitempty"`
}

// Features defines a set of feature flags which may depend on the environment at a given time
type Features struct {
	// Only the server operator admin can launch an offering.
	OfferingLaunchOnlyByAdmin bool `json:"offeringLaunchOnlyByAdmin,omitempty" yaml:"offeringLaunchOnlyByAdmin,omitempty"`

	// GenerateIDOnCreate forces the server to generate an ID for the object on POST.
	GenerateIDOnCreate bool `json:"generateIDOnCreate,omitempty" yaml:"generateIDOnCreate,omitempty"`

	// AllowIDInBody allows the client to specify the ID of the object on POST.
	AllowIDInBody bool `json:"allowIDInBody,omitempty" yaml:"allowIDInBody,omitempty"`

	// VerifyJWTSignature verifies the signature of the JWT.
	VerifyJWTSignature bool `json:"verifyJWTSignature,omitempty" yaml:"verifyJWTSignature,omitempty"`

	// RetrieveLocalFirst determines the order of retrieval of objects when acting as proxy.
	// If true, the server will try to retrieve the object from the local cache first, and then from the remote server.
	// If false, the server will try to retrieve the object from the remote server.
	RetrieveLocalFirst bool `json:"retrieveLocalFirst,omitempty" yaml:"retrieveLocalFirst,omitempty"`

	// InsideKubeCluster indicates if the server is running inside a Kubernetes cluster, to apply proper routing rules.
	InsideKubeCluster bool `json:"insideKubeCluster,omitempty" yaml:"insideKubeCluster,omitempty"`
}

// ReadConfigFile reads and unmarshals a Config from a YAML file.
func ReadConfigFile(filename string) (*Config, error) {
	var conf Config
	b, err := os.ReadFile(filename)
	if err != nil {
		return nil, errl.Errorf("failed to read configuration from yaml file: %w", err)
	}
	if err := yaml.Unmarshal(b, &conf); err != nil {
		return nil, errl.Errorf("failed to unmarshal configuration from yaml file: %w", err)
	}
	return &conf, nil
}

// LoadConfig initializes and returns a Config struct based on the provided parameters.
// It sets up logging, selects the appropriate environment, and applies configuration options.
//
// Parameters:
//   - envir:        The environment to use ("pro", "dev2", "sbx", "lcl").
//   - debug:        Enables debug logging if true.
//
// Returns:
//   - *Config: The initialized configuration struct.
//   - error:   An error if configuration or logger setup fails.
func LoadConfig(
	envir string,
	debug bool,
) (*Config, error) {
	var conf *Config

	// Normalize to lowercase for comparisons
	envir = strings.ToLower(envir)

	// The OS environment has precedence over the parameter. We support the legacy ISBETMF_* names but we prefer TMF_*
	if en := os.Getenv("TMF_RUN_ENVIRONMENT"); en != "" {
		envir = strings.ToLower(en)
	} else if en := os.Getenv("ISBETMF_RUN_ENVIRONMENT"); en != "" {
		envir = strings.ToLower(en)
	}
	environment := Environment(envir)

	if len(envir) > 0 {
		// Choose the profile from the environment passed (copy so env overrides do not mutate globals)
		switch environment {
		case DOME_PRO:
			cp := *domeproConfig
			conf = &cp
			slog.Info("Using the DOME PRO environment")
		case DOME_PRE:
			cp := *domepreConfig
			conf = &cp
			slog.Info("Using the DOME PRE environment")
		case DOME_DEV:
			cp := *domedevConfig
			conf = &cp
			slog.Info("Using the DOME SBX environment")
		case LOCAL:
			cp := *lclConfig
			conf = &cp
			slog.Info("Using the LOCAL environment")
		case ISBE_PRE:
			cp := *isbepreConfig
			conf = &cp
			slog.Info("Using the ISBE PRE environment")
		case ISBE_DEV:
			cp := *isbedevConfig
			conf = &cp
			slog.Info("Using the ISBE DEV environment")
		case ISBE_PRO:
			cp := *isbeproConfig
			conf = &cp
			slog.Info("Using the ISBE PRO environment")
		default:
			return nil, errl.Errorf("unknown environment: %s", envir)
		}
	} else {
		// No runtime environment provided, use the config file
		fileConf, err := ReadConfigFile("tmf.yaml")
		if err != nil {
			return nil, errl.Errorf("failed to read configuration from yaml file: %w", err)
		}
		conf = fileConf
		environment = conf.Environment
		slog.Info("Using the configuration from file", "environment", conf.Environment)
	}

	conf.Debug = debug

	// Check for overrides with environment variables

	proxyEnabled := os.Getenv("TMF_PROXY_ENABLED")
	if proxyEnabled == "" {
		proxyEnabled = os.Getenv("ISBETMF_PROXY_ENABLED")
	}
	proxyEnabled = strings.ToLower(proxyEnabled)
	switch proxyEnabled {
	case "true":
		conf.ProxyEnabled = true
	case "false":
		conf.ProxyEnabled = false
	}
	slog.Info("Proxy", slog.Bool("enabled", conf.ProxyEnabled))

	// If there is no proxy, we need to generate the IDs on create
	if !conf.ProxyEnabled {
		conf.Features.GenerateIDOnCreate = true
	}

	remoteTMFServer := os.Getenv("TMF_REMOTE_SERVER")
	if remoteTMFServer == "" {
		remoteTMFServer = os.Getenv("ISBETMF_REMOTE_SERVER")
	}
	if remoteTMFServer != "" {
		parsed, err := types.ParseBaseURL(remoteTMFServer)
		if err != nil {
			return nil, errl.Errorf("invalid remote TMF server URL: %w", err)
		}
		conf.RemoteTMFServer = parsed
	}
	if conf.ProxyEnabled {
		if conf.Features.InsideKubeCluster {
			slog.Info("RemoteTMFServer", slog.String("mode", "internal Kubernetes cluster"))
		} else {
			// It is an error to supply an empty remote server URL
			if conf.RemoteTMFServer.IsZero() {
				return nil, errl.Errorf("remote TMF server URL is empty")
			}

			// Make sure it uses https
			if !conf.RemoteTMFServer.IsHTTPS() {
				return nil, errl.Errorf("remote TMF server URL must start with https://")
			}

			slog.Info("RemoteTMFServer", slog.String("url", conf.RemoteTMFServer.String()))
		}
	}

	verifierServer := os.Getenv("TMF_VERIFIER")
	if verifierServer == "" {
		verifierServer = os.Getenv("ISBETMF_VERIFIER")
	}
	if verifierServer != "" {
		parsed, err := types.ParseBaseURL(verifierServer)
		if err != nil {
			return nil, errl.Errorf("invalid verifier server URL: %w", err)
		}
		conf.VerifierServer = parsed
	}
	slog.Info("Verifier", slog.String("url", conf.VerifierServer.String()))

	// Get the admin token from the environment variable ISBETMF_ADMIN_TOKEN
	adminToken := os.Getenv("TMF_ADMIN_TOKEN")
	if adminToken == "" {
		adminToken = os.Getenv("ISBETMF_ADMIN_TOKEN")
	}
	if adminToken == "" {
		// For local testing, use the testing token. For other environments, it is compulsory
		if environment == LOCAL {
			// Generate a new random token for local testing
			adminToken = generateRandomToken()
			fmt.Printf("Generated testing admin token: %s\n", adminToken)
		} else {
			return nil, errl.Errorf("TMF_ADMIN_TOKEN not set for environment %s", environment)
		}
	}

	conf.AdminToken = adminToken

	return conf, nil

}

func generateRandomToken() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (c *Config) IsDOME() bool {
	return c.Environment == DOME_PRO || c.Environment == DOME_PRE || c.Environment == DOME_DEV || c.Environment == LOCAL
}

func (c *Config) IsISBE() bool {
	return c.Environment == ISBE_PRE || c.Environment == ISBE_DEV
}
