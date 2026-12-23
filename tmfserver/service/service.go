package service

import (
	_ "embed"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/notifications"
	"github.com/DOME-Marketplace/tmfgo/types"
)

// The DOME implementation has some non-conformances with the TMF specifications, and this is to bypass them.
var DOMEHacks = true

// Request and HttpAction are aliases to the definitions in types package
type Request = types.Request
type HttpAction = types.HttpAction

var HttpActionFromMethod = types.HttpActionFromMethod

const (
	ActionREAD    = types.ActionREAD
	ActionCREATE  = types.ActionCREATE
	ActionREPLACE = types.ActionREPLACE
	ActionUPDATE  = types.ActionUPDATE
	ActionDELETE  = types.ActionDELETE
	ActionLIST    = types.ActionLIST
)

var HttpActions = types.HttpActions

// Response represents a generic HTTP response.
type Response struct {
	StatusCode int
	Headers    map[string]string
	Body       any
}

type ServerOperatorInfo struct {
	OrganizationIdentifier string
	Did                    string
	Name                   string
	Country                string
	EmailAddress           string
}

// Service is the service for the API.
type Service struct {

	// The environment where we are running
	environment config.Environment

	// The logging level
	logLevel int

	// The admin token used to authenticate the superadmin. Handle as a secret.
	adminToken string

	// Pluggable storage backend
	storage TMFStorer

	// Pluggable PDP interface
	ruleEngine Authorizer

	// The OpenID configuration to use the Verifier Server
	oid *OpenIDConfig

	// Notifications manager
	notif *notifications.Manager

	// TMF Client for proxying requests
	tmfClient *TMFClient

	// HTTP client used to verify external HTTP(S) href references
	httpClient *http.Client

	// Fressness for local objects when proxy enabled
	fressness time.Duration

	// Flag to enable/disable proxy functionality.
	// When not enabled, the service is a standard TMF Server, local only.
	// When enabled, the service is a proxy to a remote TMF Server.
	proxyEnabled bool

	// Information about us (the server operator)
	ServerOperatorOrganizationIdentifier string
	ServerOperatorDid                    string
	ServerOperatorName                   string
	ServerOperatorCountry                string
	ServerEmailAddress                   string

	AdditionalTrustedparties []ServerOperatorInfo

	// The base URL of the remote TMForum API server when we act as proxy
	RemoteTMFServer types.BaseURL

	// The power required by a caller to be considered LEAR
	LEARPower types.OnePower

	// The powers required by a caller to be able to create, update and delete a product
	ProductCreatePower types.OnePower
	ProductUpdatePower types.OnePower
	ProductDeletePower types.OnePower

	// Lazily cached ServerOperator Organization TMF ID (never evicted; operator org cannot be deleted).
	serverOpMu    sync.RWMutex
	serverOpTMFID string

	// Tracks which public resources have completed at least one RetrieveAll sync.
	syncedMu        sync.RWMutex
	syncedResources map[string]bool

	// The features of the environment
	Features config.Features
}

// NewTMFService creates a new service.
func NewTMFService(cnf *config.Config, storage TMFStorer, ruleEngine Authorizer) (*Service, error) {

	svc := &Service{}

	svc.environment = cnf.Environment
	svc.adminToken = cnf.AdminToken
	svc.storage = storage
	svc.ruleEngine = ruleEngine
	svc.Features = cnf.Features

	// Information about us (the server operator)
	svc.ServerOperatorOrganizationIdentifier = cnf.ServerOperatorOrganizationIdentifier
	svc.ServerOperatorDid = cnf.ServerOperatorDid
	svc.ServerOperatorName = cnf.ServerOperatorName
	svc.ServerOperatorCountry = cnf.ServerOperatorCountry
	svc.ServerEmailAddress = cnf.ServerEmailAddress
	svc.LEARPower = cnf.LEARPower
	svc.ProductCreatePower = cnf.ProductCreatePower
	svc.ProductUpdatePower = cnf.ProductUpdatePower
	svc.ProductDeletePower = cnf.ProductDeletePower

	// The remote TMF server when we act as a proxy to it
	// TODO: add support for internal and external proxy
	if cnf.ProxyEnabled {
		if !cnf.Features.InsideKubeCluster && cnf.RemoteTMFServer.IsZero() {
			return nil, errl.Errorf("remote TMF server not set")
		}
		svc.RemoteTMFServer = cnf.RemoteTMFServer
		svc.proxyEnabled = cnf.ProxyEnabled

		tmfClientConfig := &TMFClientConfig{
			BaseURL:      svc.RemoteTMFServer,
			Timeout:      120,
			InternalMode: cnf.Features.InsideKubeCluster,
		}

		tmfClient, err := NewClient(tmfClientConfig)
		if err != nil {
			return nil, errl.Errorf("failed to create TMF client: %w", err)
		}
		svc.tmfClient = tmfClient

		svc.fressness = cnf.ClonePeriod
		if svc.fressness == 0 {
			svc.fressness = config.DefaultClonePeriod
		}
	}

	// Retrieve the OpenId configuration of the Verifier server
	oid, err := NewOpenIDConfig(cnf.VerifierServer)
	if err != nil {
		return nil, errl.Errorf("failed to retrieve OpenID configuration: %w", err)
	}
	svc.oid = oid

	// Initialize notifications with in-memory store and HTTP delivery
	store := notifications.NewMemoryStore()
	deliver := notifications.NewHTTPDelivery(5 * time.Second)
	svc.notif = notifications.NewManager(store, deliver)

	svc.SetLogLevel(3)
	svc.httpClient = &http.Client{Timeout: 10 * time.Second}
	svc.syncedResources = make(map[string]bool)

	return svc, nil
}

func (s *Service) Storage() TMFStorer {
	return s.storage
}

func (s *Service) AdminToken() string {
	return s.adminToken
}

func (s *Service) Environment() config.Environment {
	return s.environment
}

func (s *Service) LogLevel() int {
	return s.logLevel
}

func (s *Service) SetLogLevel(logLevel int) {
	s.logLevel = logLevel
}

func (s *Service) markResourceSynced(resourceName string) {
	key := strings.ToLower(resourceName)
	s.syncedMu.Lock()
	if s.syncedResources == nil {
		s.syncedResources = make(map[string]bool)
	}
	s.syncedResources[key] = true
	s.syncedMu.Unlock()
}

func (s *Service) isResourceSynced(resourceName string) bool {
	key := strings.ToLower(resourceName)
	s.syncedMu.RLock()
	synced := s.syncedResources[key]
	s.syncedMu.RUnlock()
	return synced
}

func (s *Service) IsDOME() bool {
	return s.environment == config.DOME_PRO || s.environment == config.DOME_PRE || s.environment == config.DOME_DEV || s.environment == config.LOCAL
}

func (s *Service) IsISBE() bool {
	return s.environment == config.ISBE_PRE || s.environment == config.ISBE_DEV
}

// ToKebabCase converts a camelCase string to kebab-case.
// For example: "productOffering" becomes "product-offering".
func ToKebabCase(s string) string {
	var matchFirstCap = regexp.MustCompile("(.)([A-Z][a-z]+)")
	var matchAllCap = regexp.MustCompile("([a-z0-9])([A-Z])")

	snake := matchFirstCap.ReplaceAllString(s, "${1}-${2}")
	snake = matchAllCap.ReplaceAllString(snake, "${1}-${2}")
	return strings.ToLower(snake)
}

// LifecycleStatusMandatory defines which TMF resources require the lifecycleStatus field as mandatory.
// The map key is the resource name, and the value is the default lifecycleStatus value to set if missing.
// The keys are in lowercase to facilitate case-independent lookup.
var LifecycleStatusMandatory = map[string]string{
	// TMF620
	"catalog":              "In Study",
	"category":             "In Study",
	"productOffering":      "In Study",
	"productOfferingPrice": "In Study",
	"productSpecification": "In Study",

	// TMF633
	"serviceCandidate":     "In Study",
	"serviceCatalog":       "In Study",
	"serviceCategory":      "In Study",
	"serviceSpecification": "In Study",

	// TMF634
	"LogicalResourceSpecification":  "In Study",
	"PhysicalResourceSpecification": "In Study",
	"ResourceCandidate":             "In Study",
	"ResourceCatalog":               "In Study",
	"ResourceCategory":              "In Study",
	"ResourceFunctionSpecification": "In Study",
	"ResourceSpecification":         "In Study",

	// TMF635
	"UsageSpecification": "In Study",

	// TMF651
	"AgreementSpecification": "In Study",
}
