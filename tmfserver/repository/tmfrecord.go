package repository

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
)

// HashCanonicalJSON returns the lowercase hex SHA-256 hash of already-canonical JSON bytes
// (such as output produced directly by encoding/json.Marshal on a map).
func HashCanonicalJSON(canonical []byte) string {
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// ComputeContentHash returns the lowercase hex SHA-256 hash of content.
// When content is valid JSON, it canonicalizes the JSON (compact encoding with
// lexicographically sorted object keys and preserved number precision) so
// whitespace or key-order differences produce the same hash.
func ComputeContentHash(content []byte) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	canonical := bytes.TrimSpace(content)
	if err := dec.Decode(&v); err == nil {
		if encoded, err := json.Marshal(v); err == nil {
			canonical = encoded
		}
	}
	return HashCanonicalJSON(canonical)
}

// SetContent replaces the record's raw JSON content, recomputes contentHash,
// and clears the cached contentMap so callers cannot leave them out of sync.
func (o *TMFRecord) SetContent(content []byte) {
	o.content = content
	o.contentHash = ComputeContentHash(content)
	o.contentMap = nil
}

// NewTMFRecord creates a new TMFObject in storage format
func NewTMFRecord(id, objectType, version, apiVersion, lastUpdate string, content []byte) *TMFRecord {
	now := time.Now()

	o := &TMFRecord{
		id:          id,
		objectType:  objectType,
		version:     version,
		apiVersion:  apiVersion,
		lastUpdate:  lastUpdate,
		content:     content,
		contentHash: ComputeContentHash(content),
		createdAt:   now.Unix(),
		updatedAt:   now.Unix(),
	}

	return o
}

// Read-only accessors for TMFRecord fields.

func (o *TMFRecord) ID() string                    { return o.id }
func (o *TMFRecord) Type() string                  { return o.objectType }
func (o *TMFRecord) Version() string               { return o.version }
func (o *TMFRecord) APIVersion() string            { return o.apiVersion }
func (o *TMFRecord) Seller() string                { return o.seller }
func (o *TMFRecord) SellerOperator() string        { return o.sellerOperator }
func (o *TMFRecord) Buyer() string                 { return o.buyer }
func (o *TMFRecord) BuyerOperator() string         { return o.buyerOperator }
func (o *TMFRecord) LastUpdate() string            { return o.lastUpdate }
func (o *TMFRecord) Content() []byte               { return bytes.Clone(o.content) }
func (o *TMFRecord) ContentHash() string           { return o.contentHash }
func (o *TMFRecord) CreatedAt() int64              { return o.createdAt }
func (o *TMFRecord) UpdatedAt() int64              { return o.updatedAt }
func (o *TMFRecord) Validations() ValidationResult { return o.validations }

// Mutators for TMFRecord fields.

func (o *TMFRecord) SetID(id string)                 { o.id = id }
func (o *TMFRecord) SetType(objectType string)       { o.objectType = objectType }
func (o *TMFRecord) SetLastUpdate(lastUpdate string) { o.lastUpdate = lastUpdate }
func (o *TMFRecord) SetCreatedAt(unix int64)         { o.createdAt = unix }

func (o *TMFRecord) SetBuyerID(buyerID string) {
	if !strings.HasPrefix(buyerID, "did:elsi:") {
		buyerID = "did:elsi:" + buyerID
	}
	o.buyer = buyerID
}

func (o *TMFRecord) SetSellerID(sellerID string) {
	if !strings.HasPrefix(sellerID, "did:elsi:") {
		sellerID = "did:elsi:" + sellerID
	}
	o.seller = sellerID
}

// GetCreatedAt returns the time.Time representation of the Unix timestamp of the internal field createdAt
func (o *TMFRecord) GetCreatedAt() time.Time {
	return time.Unix(o.createdAt, 0)
}

// GetUpdatedAt returns the time.Time representation of the Unix timestamp of the internal field updatedAt
func (o *TMFRecord) GetUpdatedAt() time.Time {
	return time.Unix(o.updatedAt, 0)
}

// Validate validates the TMFObject.
// It returns an error if the object is invalid, and detailed validations are in o.validations
func (o *TMFRecord) Validate() error {
	// We need to unmarshal the JSON to a Map
	// Doing this we get the validations performed and the result in o.validations
	_, err := o.ToTMFObjectMap()
	return err
}

// ToTMFObjectMap returns a TMFObjectMap reusing any previous marshalling and validation.
// To force to always marshal of o.content and running validations, use o.MustToTMFObjectMap
// After the call, the validations results are in o.validations
func (o *TMFRecord) ToTMFObjectMap() (TMFObjectMap, error) {
	if o == nil {
		return nil, errl.Errorf("object is nil")
	}
	if o.contentMap != nil {
		return o.contentMap, nil
	}

	return o.MustToTMFObjectMap()
}

// MustToTMFObjectMap returns a TMFObjectMap after running validations
func (o *TMFRecord) MustToTMFObjectMap() (TMFObjectMap, error) {

	omap, err := NewTMFObjectMap(o.content)
	if err != nil {
		o.validations.ObjectID = o.id
		o.validations.ObjectType = o.objectType
		o.validations.Valid = false
		o.validations.Timestamp = time.Now()
		o.validations.Errors = append(o.validations.Errors, ValidationError{
			Field:   "object",
			Message: errl.Error(err).Error(),
			Code:    "INVALID_OBJECT",
		})

		err = errl.Errorf("failed to unmarshal object content: %w", err)
		return nil, err
	}

	o.validations = omap.Validate(o.objectType)
	if len(o.validations.Errors) > 0 {
		slog.Error("invalid object", "id", o.id, "type", o.objectType, "errors", o.validations.String())
		return nil, errl.Errorf("invalid object: %s", o.validations.String())
	}

	o.contentMap = omap

	return o.contentMap, nil
}
