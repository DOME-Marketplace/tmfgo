package harness

import "github.com/DOME-Marketplace/tmfgo/types"

const (
	// ServerOperatorOrgID and ServerOperatorDID match the DOME_DEV profile so the
	// same actor set works identically in both Standalone and DOME_DEV proxy modes.
	ServerOperatorOrgID = "VATES-A15456585"
	ServerOperatorDID   = "did:elsi:" + ServerOperatorOrgID

	SellerOrgID  = "VATES-E2E-SELLER1"
	BuyerOrgID   = "VATES-E2E-BUYER1"
	ForeignOrgID = "VATES-E2E-FOREIGN1"
)

var (
	PowerLEAR = types.OnePower{
		Type:     "domain",
		Domain:   "DOME",
		Function: "Onboarding",
		Action:   []string{"execute"},
	}
	PowerCreate = types.OnePower{
		Type:     "domain",
		Domain:   "DOME",
		Function: "ProductOffering",
		Action:   []string{"Create"},
	}
	PowerUpdate = types.OnePower{
		Type:     "domain",
		Domain:   "DOME",
		Function: "ProductOffering",
		Action:   []string{"Update"},
	}
	PowerDelete = types.OnePower{
		Type:     "domain",
		Domain:   "DOME",
		Function: "ProductOffering",
		Action:   []string{"Delete"},
	}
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

// Actors provides ready-to-use DOME test personas.
var Actors = ActorSet{
	Anonymous: Actor{
		Name:      "Anonymous",
		Anonymous: true,
	},
	ServerOperatorLEAR: Actor{
		Name:         "ServerOperatorLEAR",
		OrgID:        ServerOperatorOrgID,
		OrgName:      "ALTIA CONSULTORES SA",
		Country:      "ES",
		CommonName:   "Server Operator LEAR",
		Email:        "operator-lear@e2e.example",
		SerialNumber: "SN-OP-LEAR",
		Powers:       []types.OnePower{PowerLEAR},
	},
	ServerOperatorNoPowers: Actor{
		Name:         "ServerOperatorNoPowers",
		OrgID:        ServerOperatorOrgID,
		OrgName:      "ALTIA CONSULTORES SA",
		Country:      "ES",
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
		Powers:       []types.OnePower{PowerLEAR},
	},
	SellerCreateOnly: Actor{
		Name:         "SellerCreateOnly",
		OrgID:        SellerOrgID,
		OrgName:      "E2E Seller Org",
		Country:      "ES",
		CommonName:   "Seller Create Only",
		Email:        "seller-create@e2e.example",
		SerialNumber: "SN-SELLER-CREATE",
		Powers:       []types.OnePower{PowerCreate},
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
		Powers:       []types.OnePower{PowerLEAR},
	},
	ForeignLEAR: Actor{
		Name:         "ForeignLEAR",
		OrgID:        ForeignOrgID,
		OrgName:      "E2E Foreign Org",
		Country:      "ES",
		CommonName:   "Foreign LEAR",
		Email:        "foreign-lear@e2e.example",
		SerialNumber: "SN-FOREIGN-LEAR",
		Powers:       []types.OnePower{PowerLEAR},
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
		Powers:       []types.OnePower{PowerLEAR},
	},
}
