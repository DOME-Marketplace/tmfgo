package harness

import (
	"strings"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/types"
)

const (
	SellerOrgID  = "VATES-E2E-SELLER1"
	BuyerOrgID   = "VATES-E2E-BUYER1"
	ForeignOrgID = "VATES-E2E-FOREIGN1"
)

// Actor describes a caller identity used to mint JWT access tokens for E2E CTK tests.
type Actor struct {
	Name         string
	OrgID        string
	OrgName      string
	Country      string
	CommonName   string
	Email        string
	SerialNumber string
	Anonymous    bool
	Tampered     bool
	Powers       []types.OnePower
}

// ActorSet holds the standard personas exercised across the CTK authorization suites.
type ActorSet struct {
	Anonymous              Actor
	ServerOperatorLEAR     Actor
	ServerOperatorNoPowers Actor
	SellerLEAR             Actor
	SellerCreateOnly       Actor
	SellerNoPowers         Actor
	BuyerLEAR              Actor
	ForeignLEAR            Actor
	TamperedSeller         Actor
}

// NewActorSet builds the standard DOME test personas using server operator metadata
// and power definitions loaded from cfg (tmf.yaml).
func NewActorSet(cfg *config.Config) ActorSet {
	opOrgID := strings.TrimPrefix(strings.TrimSpace(cfg.ServerOperatorOrganizationIdentifier), "did:elsi:")
	opName := strings.TrimSpace(cfg.ServerOperatorName)
	if opName == "" {
		opName = "Server Operator"
	}
	opCountry := strings.TrimSpace(cfg.ServerOperatorCountry)
	if opCountry == "" {
		opCountry = "ES"
	}

	learPower := cfg.LEARPower
	createPower := cfg.ProductCreatePower

	return ActorSet{
		Anonymous: Actor{
			Name:      "Anonymous",
			Anonymous: true,
		},
		ServerOperatorLEAR: Actor{
			Name:         "ServerOperatorLEAR",
			OrgID:        opOrgID,
			OrgName:      opName,
			Country:      opCountry,
			CommonName:   "Server Operator LEAR",
			Email:        "operator-lear@e2e.example",
			SerialNumber: "SN-OP-LEAR",
			Powers:       []types.OnePower{learPower},
		},
		ServerOperatorNoPowers: Actor{
			Name:         "ServerOperatorNoPowers",
			OrgID:        opOrgID,
			OrgName:      opName,
			Country:      opCountry,
			CommonName:   "Server Operator No Powers",
			Email:        "operator-nopwr@e2e.example",
			SerialNumber: "SN-OP-NOPWR",
		},
		SellerLEAR: Actor{
			Name:         "SellerLEAR",
			OrgID:        SellerOrgID,
			OrgName:      "E2E Seller Org",
			Country:      "ES",
			CommonName:   "Seller LEAR",
			Email:        "seller-lear@e2e.example",
			SerialNumber: "SN-SELLER-LEAR",
			Powers:       []types.OnePower{learPower},
		},
		SellerCreateOnly: Actor{
			Name:         "SellerCreateOnly",
			OrgID:        SellerOrgID,
			OrgName:      "E2E Seller Org",
			Country:      "ES",
			CommonName:   "Seller Create Only",
			Email:        "seller-create@e2e.example",
			SerialNumber: "SN-SELLER-CREATE",
			Powers:       []types.OnePower{createPower},
		},
		SellerNoPowers: Actor{
			Name:         "SellerNoPowers",
			OrgID:        SellerOrgID,
			OrgName:      "E2E Seller Org",
			Country:      "ES",
			CommonName:   "Seller No Powers",
			Email:        "seller-nopwr@e2e.example",
			SerialNumber: "SN-SELLER-NOPWR",
		},
		BuyerLEAR: Actor{
			Name:         "BuyerLEAR",
			OrgID:        BuyerOrgID,
			OrgName:      "E2E Buyer Org",
			Country:      "ES",
			CommonName:   "Buyer LEAR",
			Email:        "buyer-lear@e2e.example",
			SerialNumber: "SN-BUYER-LEAR",
			Powers:       []types.OnePower{learPower},
		},
		ForeignLEAR: Actor{
			Name:         "ForeignLEAR",
			OrgID:        ForeignOrgID,
			OrgName:      "E2E Foreign Org",
			Country:      "ES",
			CommonName:   "Foreign LEAR",
			Email:        "foreign-lear@e2e.example",
			SerialNumber: "SN-FOREIGN-LEAR",
			Powers:       []types.OnePower{learPower},
		},
		TamperedSeller: Actor{
			Name:         "TamperedSeller",
			OrgID:        SellerOrgID,
			OrgName:      "E2E Seller Org",
			Country:      "ES",
			CommonName:   "Tampered Seller",
			Email:        "tampered@e2e.example",
			SerialNumber: "SN-TAMPERED",
			Tampered:     true,
			Powers:       []types.OnePower{learPower},
		},
	}
}
