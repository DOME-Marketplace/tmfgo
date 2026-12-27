package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/mattn/go-sqlite3"
)

// CreateTMFTableSQL is the SQL statement to create the table 'tmf_object', holding all objects of all types
//
// The most important field is "content", which stores the TM Forum object in SQLite jsonb format.
// Many other fields are just a copy of some fields in the "content" field, to facilitate SQL queries.
// The code is responsible for maintaining these "convenience" fields always in sync with the contents of the JSON object.
//
// The fields in the table are the following:
// "id": copy of the "id" field in the JSON representation.
// "type": copy of the "type" field in the JSON representation.
// "version": copy of the "version" field in the JSON representation.
// "api_version": the version of the TMF API that was used. This is for the future, as now it is always "v4".
// "seller": copy of the "seller" identification found in the "relatedParty" object with role "seller".
// "seller_operator": copy of the "seller_operator" identification found in the "relatedParty" object with role "seller_operator".
// "buyer": copy of the "buyer" identification found in the "relatedParty" object with role "buyer".
// "buyer_operator": copy of the "buyer_operator" identification found in the "relatedParty" object with role "buyer_operator".
// "last_update": copy of the "last_update" field in the JSON representation.
// "content": the content of the object in JSON format.
// "random": a random value to be used in queries for random ordering of lists, to make them fairer when presented to users.
// "created_at": the creation time of the object in Unix format (e.g. 123456789012)
// "updated_at": the update time of the object in Unix format (e.g. 123456789012)
const CreateTMFTableSQL = `CREATE TABLE IF NOT EXISTS tmf_object (
	"id" TEXT NOT NULL,
	"type" TEXT NOT NULL,
	"version" TEXT DEFAULT '',
	"api_version" TEXT DEFAULT '',
	"seller" TEXT DEFAULT '',
	"seller_operator" TEXT DEFAULT '',
	"buyer" TEXT DEFAULT '',
	"buyer_operator" TEXT DEFAULT '',
	"last_update" TEXT DEFAULT '',
	"content" BLOB NOT NULL,
	"content_hash" TEXT DEFAULT '',
	"random" INTEGER DEFAULT 0,
	"created_at" INTEGER,
	"updated_at" INTEGER,
	PRIMARY KEY ("id", "type")
);`

// TMFRecord represents the storage format of a generic TMForum object, associated to a record in the database.
type TMFRecord struct {
	id             string
	objectType     string
	version        string
	apiVersion     string
	seller         string
	sellerOperator string
	buyer          string
	buyerOperator  string
	lastUpdate     string
	content        []byte
	contentHash    string
	random         int
	createdAt      int64
	updatedAt      int64
	contentMap     TMFObjectMap
	validations    ValidationResult
}

// VacuumSQL is the SQL statement to vacuum the database
const VacuumSQL = `VACUUM;`

// DBService is the database layer for TMF objects.
type DBService struct {
	db                 *sql.DB
	server_operator_id string
	stopMaintenance    chan struct{}
	closeOnce          sync.Once
}

// NewDBService creates a new database service.
func NewDBService(dbName string, serverOperatorID string) (*DBService, error) {

	// Build the connection string with the parameters we want to use.
	// We specify the parameters even if they are the default ones, to make it explicit.

	// _journal_mode=WAL Enables Write-Ahead Logging for high concurrency (many readers, one writer).
	dbName = "file:" + dbName + "?_journal_mode=WAL"

	// _cache_size=-10000 Sets the cache size to 10000 kilobytes (10MB) instead of the default 2MB,
	// which is a good balance between performance and memory usage.
	// The negative sign indicates that the cache size is in kilobytes, not pages.
	dbName = dbName + "&_cache_size=-10000"

	// _busy_timeout=5000 Sets the 5 seconds timeout that the connection will wait and retry when the database is locked,
	// to mitigate the SQLITE_BUSY errors.
	dbName = dbName + "&_busy_timeout=5000"

	// _foreign_keys=on Enforces foreign key constraints.
	dbName = dbName + "&_foreign_keys=on"

	// _synchronous=NORMAL Offers a good balance between data safety and performance.
	dbName = dbName + "&_synchronous=NORMAL"

	// _txlock=immediate To prevent potential deadlocks or missed busy timeouts that can occur when a read transaction
	// is implicitly upgraded to a write transaction.
	dbName = dbName + "&_txlock=immediate"

	// _cache=shared Enables shared cache mode, which allows multiple connections to share the same cache.
	dbName = dbName + "&_cache=shared"

	// _defer_foreign_keys=on Delays the enforcement of foreign key constraints until the transaction is committed.
	dbName = dbName + "&_defer_foreign_keys=on"

	// Connect to the database.
	db, err := sql.Open("sqlite3", dbName)
	if err != nil {
		return nil, errl.Errorf("failed to connect to database: %w", err)
	}
	slog.Info("db: opened", slog.String("dbName", dbName))

	// Create tables if they do not exist, and run migrations
	slog.Info("db: About to create tables if they do not exist")
	err = CreateAndMigrateTables(db)
	if err != nil {
		return nil, errl.Error(err)
	}

	repo := &DBService{
		db:                 db,
		server_operator_id: serverOperatorID,
		stopMaintenance:    make(chan struct{}),
	}

	return repo, nil
}

// CreateAndMigrateTables creates the tables in the database if they do not exist.
// It also handles automatic schema/data migration when possible.
func CreateAndMigrateTables(db *sql.DB) error {

	// Check if the migrations table exists
	migrationsTableExists, err := migrationsTableExists(db)
	if err != nil {
		return errl.Error(err)
	}

	// If it does not exist, we can create the latest schemas of the normal tables, without applying any migration
	if !migrationsTableExists {
		return createtables(db)
	}

	return RunMigrationsUp(db)
}

func createtables(db *sql.DB) error {

	if _, err := db.Exec(CreateTMFTableSQL); err != nil {
		return errl.Errorf("failed to create tmf_object table: %w", err)
	}

	if _, err := db.Exec(CreateTMFOpLogTableSQL); err != nil {
		return errl.Errorf("failed to create tmf_operation_log table: %w", err)
	}

	if err := InsertFirstMigration(db); err != nil {
		return errl.Error(err)
	}

	return nil

}

// ErrObjectExists is returned when trying to create an object that already exists.
type ErrObjectExists struct {
	ID   string
	Type string
}

func (e *ErrObjectExists) Error() string {
	return fmt.Sprintf("object with id %s and type %s already exists", e.ID, e.Type)
}

func (e *ErrObjectExists) Is(target error) bool {
	switch target.(type) {
	case *ErrObjectExists:
		return true
	default:
		return false
	}
}

// ErrObjectNotFound is returned when trying to perform an operation on an object that does not exist.
type ErrObjectNotFound struct {
	ID   string
	Type string
}

func (e *ErrObjectNotFound) Error() string {
	return fmt.Sprintf("object with id %s and type %s not found", e.ID, e.Type)
}

func (e *ErrObjectNotFound) Is(target error) bool {
	switch target.(type) {
	case *ErrObjectNotFound:
		return true
	default:
		return false
	}
}

// Close closes the database connection and signals to the maintenance task to finish
func (repo *DBService) Close() error {
	repo.closeOnce.Do(func() {
		if repo.stopMaintenance != nil {
			close(repo.stopMaintenance)
		}
	})
	return repo.db.Close()
}

// CreateObject creates a new TMF object. Returns &ErrObjectExists if the object already existed.
func (repo *DBService) CreateObject(req *types.Request, obj *TMFRecord) error {
	if obj == nil {
		return errl.Errorf("object is nil")
	}
	slog.Debug("dbLayer: createObject", slog.String("id", obj.id), slog.String("type", obj.objectType), slog.String("version", obj.version))

	// Make sure timestamps and content hash are correct
	now := time.Now()
	obj.createdAt = now.Unix()
	obj.updatedAt = now.Unix()
	if obj.contentHash == "" {
		obj.contentHash = ComputeContentHash(obj.content)
	}

	tx, err := repo.db.Begin()
	if err != nil {
		return errl.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Execute the SQL
	_, err = tx.Exec(`INSERT INTO tmf_object
		(id, type, version, api_version, seller, seller_operator, buyer, buyer_operator, last_update, content, content_hash, created_at, updated_at)
		VALUES (:id, :type, :version, :api_version, :seller, :seller_operator, :buyer, :buyer_operator, :last_update, jsonb(:content), :content_hash, :created_at, :updated_at)`,
		sql.Named("id", obj.id),
		sql.Named("type", obj.objectType),
		sql.Named("version", obj.version),
		sql.Named("api_version", obj.apiVersion),
		sql.Named("seller", obj.seller),
		sql.Named("seller_operator", obj.sellerOperator),
		sql.Named("buyer", obj.buyer),
		sql.Named("buyer_operator", obj.buyerOperator),
		sql.Named("last_update", obj.lastUpdate),
		sql.Named("content", obj.content),
		sql.Named("content_hash", obj.contentHash),
		sql.Named("created_at", obj.createdAt),
		sql.Named("updated_at", obj.updatedAt),
	)
	if err != nil {
		if sqliteErr, ok := errors.AsType[sqlite3.Error](err); ok {
			if sqliteErr.Code == sqlite3.ErrConstraint && sqliteErr.ExtendedCode == sqlite3.ErrConstraintPrimaryKey {
				return &ErrObjectExists{ID: obj.id, Type: obj.objectType}
			}
		}
		return errl.Errorf("failed to create object id=%s type=%s: %w", obj.id, obj.objectType, err)
	}

	if err := repo.recordOperation(tx, req, "CREATE", nil, obj); err != nil {
		return err
	}

	return tx.Commit()
}

// GetObject retrieves a TMF object by its ID and type.
// If the object is not found anywhere, it returns a nil object and no error.
func (repo *DBService) GetObject(req *types.Request, id, objectType string) (*TMFRecord, error) {
	slog.Debug("dbLayer: getObject", slog.String("id", id), slog.String("type", objectType))

	var obj TMFRecord
	err := repo.db.QueryRow(`
		SELECT id, type, version, api_version, seller, seller_operator, buyer, buyer_operator, last_update, json(content), content_hash, random, created_at, updated_at
		FROM tmf_object
		WHERE id = :id AND type = :type`,
		sql.Named("id", id),
		sql.Named("type", objectType),
	).Scan(
		&obj.id, &obj.objectType, &obj.version, &obj.apiVersion,
		&obj.seller, &obj.sellerOperator, &obj.buyer, &obj.buyerOperator,
		&obj.lastUpdate, &obj.content, &obj.contentHash, &obj.random, &obj.createdAt, &obj.updatedAt,
	)

	if err == sql.ErrNoRows {
		slog.Info("DBLayer: Object not found", slog.String("id", id), slog.String("type", objectType))
		return nil, nil // Object not found
	} else if err != nil {
		err = errl.Errorf("failed to get object id=%s type=%s: %w", id, objectType, err)
	}
	return &obj, err
}

// UpdateObject updates an existing TMF object row.
//
// Returns:
//   - ErrObjectNotFound  – no row exists for the given (id, type).
func (repo *DBService) UpdateObject(req *types.Request, obj *TMFRecord) error {
	if obj == nil {
		return errl.Errorf("object is nil")
	}
	slog.Debug("dbLayer: UpdateObject", slog.String("id", obj.id), slog.String("type", obj.objectType), slog.String("version", obj.version))

	tx, err := repo.db.Begin()
	if err != nil {
		return errl.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	oldObj, err := repo.getObjectWithTx(tx, obj.id, obj.objectType)
	if err != nil {
		return err
	}
	if oldObj == nil {
		return &ErrObjectNotFound{ID: obj.id, Type: obj.objectType}
	}

	// Make sure timestamps and content hash are correct
	obj.updatedAt = time.Now().Unix()
	if obj.contentHash == "" {
		obj.contentHash = ComputeContentHash(obj.content)
	}

	// Update the row for this object, storing the latest version and content.
	// Note: seller and buyer are intentionally excluded from the SET clause – they cannot
	// be changed after the object is created.
	res, err := tx.Exec(`UPDATE tmf_object
		SET   version      = :version,
		      last_update  = :last_update,
		      content      = jsonb(:content),
		      content_hash = :content_hash,
		      updated_at   = :updated_at
		WHERE id      = :id
		  AND type    = :type`,
		sql.Named("version", obj.version),
		sql.Named("last_update", obj.lastUpdate),
		sql.Named("content", obj.content),
		sql.Named("content_hash", obj.contentHash),
		sql.Named("updated_at", obj.updatedAt),
		sql.Named("id", obj.id),
		sql.Named("type", obj.objectType),
	)
	if err != nil {
		return errl.Errorf("failed to update object id=%s type=%s: %w", obj.id, obj.objectType, err)
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return errl.Errorf("failed to get rows affected object id=%s type=%s: %w", obj.id, obj.objectType, err)
	}

	if rowsAffected == 0 {
		return &ErrObjectNotFound{ID: obj.id, Type: obj.objectType}
	}

	if err := repo.recordOperation(tx, req, "UPDATE", oldObj, obj); err != nil {
		return err
	}

	return tx.Commit()
}

// UpsertStatus reports whether UpsertObjectWithStatus inserted, updated, or
// only touched an existing record whose canonical content hash was unchanged.
type UpsertStatus int

const (
	UpsertCreated UpsertStatus = iota
	UpsertUpdated
	UpsertUnchanged
)

// UpsertObject creates or updates a TMF object.
//
// Semantics:
//   - If no row exists for the given (id, type): the object is inserted.
//   - If the same (id, type) already exists and canonical content hash changed:
//     the row is updated in-place (version, content, content_hash, last_update, updated_at).
//     Seller and buyer are NOT changed.
//   - If the same (id, type) already exists and canonical content hash matches:
//     updated_at is touched (and content_hash backfilled if empty) without recording an audit log entry.
func (repo *DBService) UpsertObject(req *types.Request, obj *TMFRecord) error {
	_, err := repo.UpsertObjectWithStatus(req, obj)
	return err
}

// UpsertObjectWithStatus behaves like UpsertObject and returns whether the row
// was created, updated, or unchanged (with updated_at touched).
func (repo *DBService) UpsertObjectWithStatus(req *types.Request, obj *TMFRecord) (UpsertStatus, error) {
	if obj == nil {
		return UpsertUnchanged, errl.Errorf("object is nil")
	}
	slog.Debug("dbLayer: UpsertObject", slog.String("id", obj.id), slog.String("type", obj.objectType), slog.String("version", obj.version))

	if obj.contentHash == "" {
		obj.contentHash = ComputeContentHash(obj.content)
	}

	tx, err := repo.db.Begin()
	if err != nil {
		return UpsertUnchanged, errl.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Try to retrieve object to check if we already have it in our local database
	// An object not found is not an error, instead we get a nil object and no error.
	oldObj, err := repo.getObjectWithTx(tx, obj.id, obj.objectType)
	if err != nil {
		return UpsertUnchanged, err
	}

	now := time.Now()
	obj.updatedAt = now.Unix()

	if oldObj == nil {
		// We dont have the object, must insert it
		obj.createdAt = now.Unix()

		_, err = tx.Exec(`INSERT INTO tmf_object
			(id, type, version, api_version, seller, seller_operator, buyer, buyer_operator, last_update, content, content_hash, created_at, updated_at)
			VALUES (:id, :type, :version, :api_version, :seller, :seller_operator, :buyer, :buyer_operator, :last_update, jsonb(:content), :content_hash, :created_at, :updated_at)`,
			sql.Named("id", obj.id),
			sql.Named("type", obj.objectType),
			sql.Named("version", obj.version),
			sql.Named("api_version", obj.apiVersion),
			sql.Named("seller", obj.seller),
			sql.Named("seller_operator", obj.sellerOperator),
			sql.Named("buyer", obj.buyer),
			sql.Named("buyer_operator", obj.buyerOperator),
			sql.Named("last_update", obj.lastUpdate),
			sql.Named("content", obj.content),
			sql.Named("content_hash", obj.contentHash),
			sql.Named("created_at", obj.createdAt),
			sql.Named("updated_at", obj.updatedAt),
		)
		if err != nil {
			return UpsertUnchanged, errl.Errorf("failed to insert object id=%s type=%s: %w", obj.id, obj.objectType, err)
		}

		// Record the CREATED operation
		if err := repo.recordOperation(tx, req, "CREATE", nil, obj); err != nil {
			return UpsertUnchanged, err
		}

		if err := tx.Commit(); err != nil {
			return UpsertUnchanged, err
		}
		return UpsertCreated, nil
	}

	oldHash := oldObj.contentHash
	if oldHash == "" {
		oldHash = ComputeContentHash(oldObj.content)
	}
	if oldHash == obj.contentHash {
		// Content is identical: touch updated_at (and backfill content_hash if missing) without writing an op log.
		_, err = tx.Exec(`UPDATE tmf_object
			SET   updated_at   = :updated_at,
			      content_hash = :content_hash
			WHERE id   = :id
			  AND type = :type`,
			sql.Named("updated_at", obj.updatedAt),
			sql.Named("content_hash", obj.contentHash),
			sql.Named("id", obj.id),
			sql.Named("type", obj.objectType),
		)
		if err != nil {
			return UpsertUnchanged, errl.Errorf("failed to touch object id=%s type=%s: %w", obj.id, obj.objectType, err)
		}
		slog.Debug("dbLayer: UpsertObject - Object not changed, touched updated_at", slog.String("id", obj.id), slog.String("type", obj.objectType))
		if err := tx.Commit(); err != nil {
			return UpsertUnchanged, err
		}
		return UpsertUnchanged, nil
	}

	obj.createdAt = oldObj.createdAt

	_, err = tx.Exec(`UPDATE tmf_object
		SET   version      = :version,
		      last_update  = :last_update,
		      content      = jsonb(:content),
		      content_hash = :content_hash,
		      updated_at   = :updated_at
		WHERE id      = :id
		  AND type    = :type`,
		sql.Named("version", obj.version),
		sql.Named("last_update", obj.lastUpdate),
		sql.Named("content", obj.content),
		sql.Named("content_hash", obj.contentHash),
		sql.Named("updated_at", obj.updatedAt),
		sql.Named("id", obj.id),
		sql.Named("type", obj.objectType),
	)
	if err != nil {
		return UpsertUnchanged, errl.Errorf("failed to update object id=%s type=%s: %w", obj.id, obj.objectType, err)
	}

	if err := repo.recordOperation(tx, req, "UPDATE", oldObj, obj); err != nil {
		return UpsertUnchanged, err
	}

	if err := tx.Commit(); err != nil {
		return UpsertUnchanged, err
	}
	return UpsertUpdated, nil
}

// CountObjectsUpdatedBefore counts objects matching resourceName (case-insensitive)
// whose updated_at timestamp is strictly less than beforeUnix.
func (repo *DBService) CountObjectsUpdatedBefore(resourceName string, beforeUnix int64) (int, error) {
	var count int
	err := repo.db.QueryRow(
		`SELECT COUNT(*) FROM tmf_object WHERE LOWER(type) = LOWER(?) AND updated_at < ?`,
		resourceName,
		beforeUnix,
	).Scan(&count)
	if err != nil {
		return 0, errl.Errorf("counting unseen objects for type=%s: %w", resourceName, err)
	}
	return count, nil
}

// DeleteObject deletes a TMF object by its ID and type.
func (repo *DBService) DeleteObject(req *types.Request, id, resourceName string) error {
	slog.Debug("dbLayer: deleteObject", slog.String("id", id), slog.String("type", resourceName))

	tx, err := repo.db.Begin()
	if err != nil {
		return errl.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	oldObj, err := repo.getObjectWithTx(tx, id, resourceName)
	if err != nil {
		return err
	}

	// Execute the SQL
	res, err := tx.Exec("DELETE FROM tmf_object WHERE id = ? AND type = ?", id, resourceName)
	if err != nil {
		return errl.Errorf("failed to delete object id=%s type=%s: %w", id, resourceName, err)
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return errl.Errorf("failed to get rows affected object id=%s type=%s: %w", id, resourceName, err)
	}

	if rowsAffected > 0 {
		if err := repo.recordOperation(tx, req, "DELETE", oldObj, nil); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// ObjectFilter is a function that filters TMF objects. If it returns false, the object is excluded from the result.
type ObjectFilter func(obj *TMFRecord) bool

// ListObjects retrieves TMF objects of a given type, returning only the latest version for each unique ID.
// It supports pagination, filtering, and sorting according to TMF630 guidelines.
// filter is a callback function that is called for each object. If it returns false, the object is excluded from the result.
func (repo *DBService) ListObjects(req *types.Request, filter ObjectFilter) ([]TMFRecord, int, error) {
	healthRequest := false
	resourceName := ""
	var queryParams url.Values
	if req != nil {
		healthRequest = req.HealthRequest
		resourceName = req.ResourceName
		queryParams = req.QueryParams
	}
	if !healthRequest {
		slog.Debug("dbLayer: listObjects", "type", resourceName, "queryParams", queryParams)
	}

	// Parse the parameters according to TM Forum specs and build the SELECT
	baseQuery, args, limit, offset, err := BuildSelectFromParms(resourceName, queryParams)
	if err != nil {
		return nil, 0, errl.Errorf("failed to build select query: %w", err)
	}
	if !healthRequest {
		slog.Debug("dbLayer: listObjects SQL", "sql", baseQuery, "args", args)
	}

	var objs []TMFRecord
	var offsetCounter int

	// Run the SQL
	rows, err := repo.db.Query(baseQuery, args...)
	if err != nil {
		return nil, 0, errl.Errorf("performing query %s with args %v: %w", baseQuery, args, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var totalCount int

	// Loop through rows, using Scan to assign column data to struct fields.
	for rows.Next() {
		var obj TMFRecord
		if err := rows.Scan(&obj.id, &obj.objectType, &obj.version, &obj.apiVersion,
			&obj.seller, &obj.buyer, &obj.lastUpdate, &obj.content, &obj.contentHash, &obj.createdAt, &obj.updatedAt, &totalCount); err != nil {

			return nil, 0, errl.Errorf("iterating over rows in query %s with args %v: %w", baseQuery, args, err)

		}

		// When limit=0, we only needed the first row to read totalCount from COUNT(*) OVER().
		if limit == 0 {
			break
		}

		// Callback to the caller for filtering/ammendment of the object
		if filter != nil && !filter(&obj) {
			// The callback said that we should not include this object
			continue
		}

		// If the object has passed all checks, we still have to discard the first 'offset' objects, as specified by the user
		if offsetCounter < offset {
			offsetCounter++
			continue
		}

		// Now we add the object to the result array and check if we reached the limit as specified by the user
		objs = append(objs, obj)

		if limit >= 0 && len(objs) >= limit {
			break
		}

	}
	if err = rows.Err(); err != nil {
		return nil, 0, errl.Errorf("performing query %s with args %v: %w", baseQuery, args, err)
	}

	return objs, totalCount, err
}

// BuildSelectFromParms creates a SELECT statement based on the query values.
// Some keys are columns in the database row, but most of them are in the JSON object in the 'content' column
// For TMF objects with same id, selects the one with the latest version.
func BuildSelectFromParms(resourceName string, queryValues url.Values) (query string, arguments []any, qlimit int, qoffset int, theerr error) {

	// Default values if the user did not specify them. -1 is equivalent to no values provided.
	// Offset and limit will not be included in the SQL query, but will be used by the caller to limit the number of objects returned,
	// after filtering is applied to the set of objects returned by the database SELECT statement.
	var limit = -1
	var offset = -1

	var queryBuilder StringRenderer
	var args []any

	// The main SELECT statement
	queryBuilder.Render(
		`SELECT id, type, version, api_version, seller, buyer, last_update, json(content), content_hash, created_at, updated_at, COUNT(*) OVER() AS total_count FROM tmf_object`,
	)

	// The main WHERE clause: normally we expect the resource name of object to be specified, but we support a query for all object types
	// There will be additionally inner SELECTs when we use the content column
	if len(resourceName) > 0 {
		queryBuilder.Render(" WHERE type = ?")
		args = append(args, resourceName)
	}

	// Build the WHERE by processing the query values specified by the user
	// Process first the fields which may restrict the result, such as lifecycleStatus, seller_operator, buyer_operator, etc.
	for key, values := range queryValues {

		// Create additional parts of the SELECT, with some special processing
		switch key {
		case "sort", "fields":
			// TODO: implement processing for these parameters. For the moment, they must be implemented by the caller.
			continue

		case "limit":
			// Just extract the value for later, it will not be used in the SELECT
			limitStr := queryValues.Get("limit")
			if limitStr != "" {
				if l, err := strconv.Atoi(limitStr); err == nil {
					limit = l
				}
			}

		case "offset":
			// Just extract the value for later, it will not be used in the SELECT
			offsetStr := queryValues.Get("offset")
			if offsetStr != "" {
				if l, err := strconv.Atoi(offsetStr); err == nil {
					offset = l
				}
			}

		case "filter":
			whereSQL, filterArgs, err := GenerateCombinedFilterQuery("tmf_object", "content", values)
			if err != nil {
				return "", nil, 0, 0, err
			}
			if whereSQL != "" {
				queryBuilder.Render(" AND ", whereSQL)
				for _, v := range filterArgs {
					args = append(args, v)
				}
			}

		case "id", "seller", "buyer":
			// Fields corresponding directly to fields in the SQL record, so we do not have to query inside the JSON "content" object
			// Special processing to allow specifying multiple values in the form 'seller=id1,id2,id3'.
			// We also support the standard HTTP query strings like 'seller=id1,id2&seller=id3'
			vals := processValues(values)

			// Use either an equality (when one element) or an inclusion expression (when several)
			if len(vals) == 1 {
				queryBuilder.Render(" AND ", key, " = ?")
			} else if len(vals) > 1 {
				queryBuilder.Render(" AND ", key, " IN ").RenderSQLList(vals)
			}
			for _, v := range vals {
				args = append(args, v)
			}

		case "category.id", "productSpecification.id":
			// Simplification of the query for common array fields at the first level of the JSON object

			object := strings.TrimSuffix(key, ".id")

			// Special processing because TMForum allows to specify multiple values
			// in the form 'lifecycleStatus=Launched,Active'
			vals := processValues(values)

			if len(vals) == 1 {
				queryBuilder.Render(
					" AND EXISTS (SELECT 1 FROM json_each(tmf_object.content, '$.", object, "') WHERE json_extract(value, '$.id') = ?)",
				)
			} else if len(vals) > 1 {
				queryBuilder.Render(
					" AND EXISTS (SELECT 1 FROM json_each(tmf_object.content, '$.", object, "') WHERE json_extract(value, '$.id') IN ").RenderSQLList(vals).Render(")")
			}
			for _, v := range vals {
				args = append(args, v)
			}

		case "organizationIdentification[*].identificationId", "organizationIdentification.identificationId",
			"individualIdentification[*].identificationId", "individualIdentification.identificationId", "individualIdentification.id":
			// Simplification of the query in the identification arrays for the special case of organization identification data
			arrayName := "organizationIdentification"
			keyName := "identificationId"

			if strings.HasPrefix("individualIdentification", key) {
				arrayName = "individualIdentification"
				keyName = "identificationId"
			}

			// Special processing because TMForum allows to specify multiple values
			// in the form 'lifecycleStatus=Launched,Active'
			vals := processValues(values)

			if len(vals) == 1 {
				queryBuilder.Render(
					" AND EXISTS (SELECT 1 FROM json_each(tmf_object.content, '$.", arrayName, "') WHERE json_extract(value, '$.", keyName, "') = ?)",
				)
			} else if len(vals) > 1 {
				queryBuilder.Render(
					" AND EXISTS (SELECT 1 FROM json_each(tmf_object.content, '$.", arrayName, "') WHERE json_extract(value, '$.", keyName, "') IN ").RenderSQLList(vals).Render(")")
			}
			for _, v := range vals {
				args = append(args, v)
			}

		default:

			// Special processing because TMForum allows to specify multiple values
			// in the form 'lifecycleStatus=Launched,Active'
			vals := processValues(values)

			// We perform special processing when the key is simple (no dots), to use a simple and more efficient SQL expression.
			pathParts := strings.Split(key, ".")
			if len(pathParts) == 1 {

				if len(vals) == 1 {
					// Support LIKE queries when there is a '%' at the beginning or at the end of the value.
					value := vals[0]
					if strings.HasPrefix(value, "%") || strings.HasSuffix(value, "%") {
						queryBuilder.Render(" AND content->>'$.", key, "' LIKE ?")
					} else {
						queryBuilder.Render(" AND content->>'$.", key, "' = ?")
					}
				} else {
					// Multi-valued IN list
					queryBuilder.Render(" AND content->>'$.", key, "' IN ").RenderSQLList(vals)
				}
				for _, v := range vals {
					args = append(args, v)
				}
			} else {
				subSql, _, err := GenerateRecursiveJSONQuery("tmf_object", key, vals)
				if err != nil {
					return "", nil, 0, 0, err
				}
				queryBuilder.Render(" AND ", subSql)
				for _, v := range vals {
					args = append(args, v)
				}
			}

		}
	}

	// Default deterministic ordering by id so pagination stays stable across requests.
	queryBuilder.Render(" ORDER BY id")

	// Build the query, with the statement and the arguments to be used
	sql := queryBuilder.String()

	return sql, args, limit, offset, nil
}

// GenerateRecursiveJSONQuery generates a SQL query to search for a value in a JSON object, given a JSON path where some elements may be arrays.
func GenerateRecursiveJSONQuery(tableName string, pathInput string, values []string) (string, string, error) {

	if len(values) == 0 {
		return "", "", fmt.Errorf("invalid values: no values provided for recursive JSON queries")
	}

	pathParts := strings.Split(pathInput, ".")

	var like StringRenderer
	like.WriteString("$")

	for _, p := range pathParts {
		field, index := extractFromBrackets(p)
		if index == "*" {
			index = "%"
		}
		if index == "" {
			like.Render('.', field, '%')
		} else {
			like.Render('.', field, '[', index, ']')
		}
	}

	if len(values) == 1 {
		sql := "EXISTS (SELECT 1 FROM json_tree(" + tableName + ".content) WHERE json_tree.fullkey LIKE '" + like.String() + "' AND json_tree.value = ?)"
		return strings.TrimSpace(sql), values[0], nil
	} else {
		var buf StringRenderer
		buf.Render("EXISTS (SELECT 1 FROM json_tree(" + tableName + ".content) WHERE json_tree.fullkey LIKE '" + like.String() + "' AND json_tree.value IN ")
		buf.RenderSQLList(values)
		buf.Render(")")
		return strings.TrimSpace(buf.String()), "", nil
	}
}

// StringRenderer is a utility for efficiently building strings by rendering values to a buffer.
type StringRenderer struct {
	strings.Builder
}

// Render renders the given inputs to the buffer.
func (r *StringRenderer) Render(inputs ...any) *StringRenderer {
	for _, s := range inputs {
		switch v := s.(type) {
		case string:
			r.WriteString(v)
		case []byte:
			r.Write(v)
		case int:
			r.WriteString(strconv.FormatInt(int64(v), 10))
		case byte:
			r.WriteByte(v)
		case rune:
			r.WriteRune(v)
		default:
			slog.Error("attemping to write something not a string, int, rune, []byte or byte: %T", s)
		}
	}
	return r
}

// Renderln renders the given inputs to the buffer, followed by a newline.
func (r *StringRenderer) Renderln(inputs ...any) *StringRenderer {
	r.Render(inputs...)
	r.Render('\n')
	return r
}

// RenderSQLList renders an SQL argument list.
// The actual values are not used, just the lengh of the list.
func (r *StringRenderer) RenderSQLList(inputs []string) *StringRenderer {
	r.Render("(")

	for i := range inputs {
		if i > 0 {
			r.Render(",")
		}
		r.Render("?")
	}
	r.Render(")")
	return r
}

// processValues converts from a slice of strings, each possibly a comma separeted set of values, to a slice of strings
func processValues(values []string) []string {
	var vals []string
	for _, v := range values {
		parts := strings.Split(v, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
			vals = append(vals, parts[i])
		}
	}
	return vals
}

func extractFromBrackets(s string) (string, string) {
	// Find the position of the opening bracket
	start := strings.Index(s, "[")
	if start == -1 {
		return s, ""
	}

	// Find the position of the closing bracket
	// We search from 'start' onwards to be safe
	end := strings.Index(s[start:], "]")
	if end == -1 {
		return s, ""
	}

	// The prefix is everything before the opening bracket
	prefix := s[:start]

	// The content is everything between '[' and ']'
	// 'end' is relative to s[start:], so the absolute position of ']' is start + end
	content := s[start+1 : start+end]

	return prefix, content
}
