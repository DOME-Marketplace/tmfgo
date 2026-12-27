package config

import (
	_ "embed"
	"net/url"
	"slices"
	"strings"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/goccy/go-yaml"
)

func init() {
	ParseActionDefinitions()
}

type Action struct {
	// The resource name, e.g., "ProductOffering", "ProductSpecification"
	Resource string `json:"resource"`

	// The action (synonym of the HTTP verb), e.g., "CREATE", "UPDATE"
	Action string `json:"action"`

	// A list of the required fields when creating/updating the object
	Required []string `json:"required"`

	// A list of all the fields in the body of the request
	Fields []string `json:"fields"`
}

func (a *Action) HasField(field string) bool {
	return slices.Contains(a.Fields, field)
}

func (a *Action) HasRequiredField(field string) bool {
	return slices.Contains(a.Required, field)
}

type Resource struct {
	// The canonical name of the resource, which may have capitalized letters, e.g. "ProductOffering"
	Name string `json:"-"`

	// The apiFamily to which the resource belongs
	ApiFamily string `json:"apiFamily"`

	// The standard path to the type of resource, ending in "/", like "/tmf-api/agreementManagement/v4/"
	BasePath string `json:"basepath"`

	// If the resource is public, it means that it can be accessed without authentication
	Public bool `json:"public"`

	// The definitions of the CREATE/UPDATE actions in this resource (some objects do not have UPDATE)
	Actions map[string]*Action `json:"actions"`

	// The set of all fields this object can have in any action
	fields []string `json:"-"`
}

func (res *Resource) ActionDefinition(action string) *Action {
	if res == nil {
		return nil
	}
	return res.Actions[action]
}

func (res *Resource) HasField(field string) bool {
	if res == nil {
		return false
	}
	return slices.Contains(res.fields, field)
}

func (res *Resource) RequiredFields() []string {
	if res == nil {
		return nil
	}
	if act := res.Actions["CREATE"]; act != nil {
		return act.Required
	}
	if act := res.Actions["UPDATE"]; act != nil {
		return act.Required
	}
	return nil
}

// NameMatch classifies how an object's @type compares to Resource.Name.
type NameMatch uint8

const (
	NameMismatch  NameMatch = iota // Completely different from Resource.Name (or nil Resource)
	NameEmpty                      // Actual value is empty
	NameWrongCase                  // Matches Resource.Name ignoring case, but with different casing
	NameExact                      // Exact match with Resource.Name
)

// MatchName compares actual against the resource's canonical Name.
func (res *Resource) MatchName(actual string) NameMatch {
	if res == nil {
		return NameMismatch
	}
	switch {
	case actual == "":
		return NameEmpty
	case actual == res.Name:
		return NameExact
	case strings.EqualFold(actual, res.Name):
		return NameWrongCase
	default:
		return NameMismatch
	}
}

// ResourceFromURN parses a DOME/ISBE NGSI-LD URN of the form:
// urn:ngsi-ld:<kebab-resource-type>:<unique-part>
// and returns its canonical *Resource definition.
func ResourceFromURN(urn string) (*Resource, error) {
	if !strings.HasPrefix(urn, "urn:ngsi-ld:") {
		return nil, errl.Errorf("missing urn:ngsi-ld: prefix")
	}
	if strings.ContainsAny(urn, " \t\r\n") {
		return nil, errl.Errorf("URN contains whitespace")
	}
	rest := strings.TrimPrefix(urn, "urn:ngsi-ld:")
	kebabType, uniquePart, ok := strings.Cut(rest, ":")
	if !ok || kebabType == "" || uniquePart == "" {
		return nil, errl.Errorf("invalid NGSI-LD URN format: %q", urn)
	}
	normalized := strings.ReplaceAll(kebabType, "-", "")
	rd := ResourceDefinition(normalized)
	if rd == nil {
		return nil, errl.Errorf("unknown resource type %q in URN %q", kebabType, urn)
	}
	return rd, nil
}

type Resources map[string]*Resource

func TypeFields(resource string) []string {
	r, ok := tmfResources[resource]
	if !ok {
		return nil
	}

	return r.fields
}

func TypeHasField(resource string, field string) bool {
	r, ok := tmfResources[resource]
	if !ok {
		return false
	}

	return slices.Contains(r.fields, field)
}

//go:generate go run ../cmd/tmf4 operations -in ../www/oapiv4/oapiv4 -out tmf_operations.yaml

//go:embed tmf_operations.yaml
var tmfOperationsYAML []byte

var tmfResources Resources
var tmfResourcesLowercase = Resources{}

// ParseActionDefinitions parses the YAML definition of the TMF resources and actions.
func ParseActionDefinitions() {
	// Parse the YAML definition
	if err := yaml.Unmarshal(tmfOperationsYAML, &tmfResources); err != nil {
		panic(errl.Errorf("failed to unmarshal tmf_operations.yaml: %w", err))
	}

	// Process the resource definitions to enable faster and more robust searches and functionality

	for resourceName, resource := range tmfResources {

		// Store the canonical name of the resource for fast lookups.
		resource.Name = resourceName

		// Append the resource name to the base path
		var err error
		resource.BasePath, err = url.JoinPath(resource.BasePath, resourceName)
		if err != nil {
			panic(errl.Errorf("failed to join path: %w", err))
		}

		// Always index by lowercase name so ResourceDefinition handles any casing.
		tmfResourcesLowercase[strings.ToLower(resourceName)] = resource

		if act := resource.Actions["CREATE"]; act != nil {
			resource.fields = act.Fields
		} else if act := resource.Actions["UPDATE"]; act != nil {
			resource.fields = act.Fields
		}

	}

}

// ResourceDefinition returns the resource definition for the given resource name.
// Returns nil if not found
func ResourceDefinition(resource string) *Resource {
	// Try direct access first (the user may have passed the resource in the correct case)
	if r := tmfResources[resource]; r != nil {
		return r
	}

	// Try with the lowercase entry, just in case the user misspelled the resource name.
	return tmfResourcesLowercase[strings.ToLower(resource)]
}

// ActionDefinition returns the action definition for the given resource and action.
// Returns nil if not found
func ActionDefinition(resource string, action string) *Action {
	res := ResourceDefinition(resource)
	if res == nil {
		return nil
	}

	act, ok := res.Actions[action]
	if !ok {
		return nil
	}

	return act

}

func PublicResourceNames() []string {
	publicResources := make([]string, 0, len(tmfResources))
	for resourceName, resource := range tmfResources {
		if resource.Public {
			publicResources = append(publicResources, resourceName)
		}
	}
	return publicResources
}

func TMFResources() Resources {
	return tmfResources
}

// The names of some special objects in the DOME ecosystem
const ProductOffering = "productOffering"
const ProductSpecification = "productSpecification"
const ProductOfferingPrice = "productOfferingPrice"
const ServiceSpecification = "serviceSpecification"
const ResourceSpecification = "resourceSpecification"
const Category = "category"
const Catalog = "catalog"
const Organization = "organization"
const Individual = "individual"

var RequiredFieldsForAllObjects = []string{
	"id", "href",
}

var RecommendedFieldsForAllObjects = []string{
	"name", "version", "lastUpdate",
}

var DoNotRequireRelatedParties = []string{
	"category",
	"individual",
	"organization",
}

var DoNotRequireBuyerInfo = []string{
	"category",
	"individual",
	"organization",
	"catalog",
	"productoffering",
	"productspecification",
	"productofferingprice",
	"resourcespecification",
	"servicespecification",
}
