package graphapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// safeDriveSearchQuery matches alphanumeric, Unicode letters, spaces, @, dots, hyphens, underscores.
// SECURITY: this whitelist prevents KQL injection in drive search queries.
var safeDriveSearchQuery = regexp.MustCompile(`^[\p{L}\p{N} @._-]+$`)

// DriveInfo is a simplified drive for output.
type DriveInfo struct {
	ID             string `json:"id"`
	Name           string `json:"name" untrusted:"true"`
	DriveType      string `json:"driveType"`
	QuotaTotal     int64  `json:"quotaTotal"`
	QuotaUsed      int64  `json:"quotaUsed"`
	QuotaRemaining int64  `json:"quotaRemaining"`
	QuotaState     string `json:"quotaState"`
	OwnerName      string `json:"ownerName,omitempty"`
	OwnerEmail     string `json:"ownerEmail,omitempty"`
	WebURL         string `json:"webUrl"`
}

// DriveItem is a simplified drive item for output.
type DriveItem struct {
	ID          string `json:"id"`
	Name        string `json:"name" untrusted:"true"`
	Size        int64  `json:"size"`
	ItemType    string `json:"itemType"`
	MimeType    string `json:"mimeType,omitempty"`
	CreatedAt   string `json:"createdDateTime"`
	ModifiedAt  string `json:"lastModifiedDateTime"`
	WebURL      string `json:"webUrl"`
	DownloadURL string `json:"-"` // pre-authenticated URL with embedded token; excluded from JSON for security
	ParentPath  string `json:"parentPath,omitempty" untrusted:"true"`
	ChildCount  int32  `json:"childCount,omitempty"`
	CreatedBy   string `json:"createdBy,omitempty" untrusted:"true"`
	ModifiedBy  string `json:"modifiedBy,omitempty" untrusted:"true"`
}

// DriveItemVersion is a simplified version entry for output.
type DriveItemVersion struct {
	ID         string `json:"id"`
	ModifiedAt string `json:"lastModifiedDateTime"`
	Size       int64  `json:"size"`
	ModifiedBy string `json:"lastModifiedBy,omitempty" untrusted:"true"`
}

// ShareLink is a simplified sharing link for output.
type ShareLink struct {
	ID       string `json:"id"`
	LinkType string `json:"type"`
	URL      string `json:"webUrl"`
	Scope    string `json:"scope"`
}

// driveWireTime is a Graph timestamp. A value without a zone offset is read in
// local time, as the SDK's JSON parser did.
type driveWireTime time.Time

func (t *driveWireTime) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if len(s) == 19 {
		s += time.Now().Format("-07:00")
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	*t = driveWireTime(parsed)
	return nil
}

func driveFormatTime(t *driveWireTime) string {
	if t == nil {
		return ""
	}
	return time.Time(*t).UTC().Format(time.RFC3339)
}

type driveWireIdentitySet struct {
	User *struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	} `json:"user"`
}

func (s *driveWireIdentitySet) userName() string {
	if s == nil || s.User == nil {
		return ""
	}
	return s.User.DisplayName
}

type driveWireDrive struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DriveType string `json:"driveType"`
	WebURL    string `json:"webUrl"`
	Quota     *struct {
		Total     int64  `json:"total"`
		Used      int64  `json:"used"`
		Remaining int64  `json:"remaining"`
		State     string `json:"state"`
	} `json:"quota"`
	Owner *driveWireIdentitySet `json:"owner"`
}

type driveWireItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	WebURL string `json:"webUrl"`
	Folder *struct {
		ChildCount int32 `json:"childCount"`
	} `json:"folder"`
	File *struct {
		MimeType string `json:"mimeType"`
	} `json:"file"`
	CreatedDateTime      *driveWireTime `json:"createdDateTime"`
	LastModifiedDateTime *driveWireTime `json:"lastModifiedDateTime"`
	ParentReference      *struct {
		Path string `json:"path"`
	} `json:"parentReference"`
	CreatedBy      *driveWireIdentitySet `json:"createdBy"`
	LastModifiedBy *driveWireIdentitySet `json:"lastModifiedBy"`
	DownloadURL    string                `json:"@microsoft.graph.downloadUrl"`
}

type driveWireVersion struct {
	ID                   string                `json:"id"`
	LastModifiedDateTime *driveWireTime        `json:"lastModifiedDateTime"`
	Size                 int64                 `json:"size"`
	LastModifiedBy       *driveWireIdentitySet `json:"lastModifiedBy"`
}

// driveWireItemReference is the parentReference sent with copy and move.
type driveWireItemReference struct {
	DriveID string `json:"driveId,omitempty"`
	ID      string `json:"id,omitempty"`
}

func driveInfoFromWire(d *driveWireDrive) DriveInfo {
	info := DriveInfo{
		ID:        d.ID,
		Name:      d.Name,
		DriveType: d.DriveType,
		WebURL:    d.WebURL,
	}
	if q := d.Quota; q != nil {
		info.QuotaTotal = q.Total
		info.QuotaUsed = q.Used
		info.QuotaRemaining = q.Remaining
		info.QuotaState = q.State
	}
	if d.Owner != nil && d.Owner.User != nil {
		info.OwnerName = d.Owner.User.DisplayName
		info.OwnerEmail = d.Owner.User.Email
	}
	return info
}

func driveItemFromWire(d *driveWireItem) DriveItem {
	item := DriveItem{
		ID:          d.ID,
		Name:        d.Name,
		Size:        d.Size,
		WebURL:      d.WebURL,
		CreatedAt:   driveFormatTime(d.CreatedDateTime),
		ModifiedAt:  driveFormatTime(d.LastModifiedDateTime),
		CreatedBy:   d.CreatedBy.userName(),
		ModifiedBy:  d.LastModifiedBy.userName(),
		DownloadURL: d.DownloadURL,
	}
	if d.Folder != nil {
		item.ItemType = "folder"
		item.ChildCount = d.Folder.ChildCount
	} else if d.File != nil {
		item.ItemType = "file"
		item.MimeType = d.File.MimeType
	}
	if d.ParentReference != nil {
		item.ParentPath = d.ParentReference.Path
	}
	return item
}

func driveVersionFromWire(v driveWireVersion) DriveItemVersion {
	return DriveItemVersion{
		ID:         v.ID,
		ModifiedAt: driveFormatTime(v.LastModifiedDateTime),
		Size:       v.Size,
		ModifiedBy: v.LastModifiedBy.userName(),
	}
}

// validateDrivePath validates a OneDrive path for safety.
func validateDrivePath(path string) error {
	if strings.ContainsRune(path, '\x00') {
		return fmt.Errorf("path contains null byte")
	}
	if len(path) > 400 {
		return fmt.Errorf("path too long: %d characters (max 400)", len(path))
	}
	clean := strings.Trim(path, "/")
	if clean == "" {
		return nil
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" {
			return fmt.Errorf("path contains empty segment")
		}
		if seg == "." || seg == ".." {
			return fmt.Errorf("path contains unsafe segment %q", seg)
		}
	}
	return nil
}

// encodePathSegments URL-encodes each path segment individually.
func encodePathSegments(path string) string {
	clean := strings.Trim(path, "/")
	if clean == "" {
		return ""
	}
	parts := strings.Split(clean, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// drivePath returns /drives/{driveID} followed by segments, each escaped with
// pathSegment.
func drivePath(driveID string, segments ...string) string {
	var b strings.Builder
	b.WriteString("/drives/")
	b.WriteString(pathSegment(driveID))
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(pathSegment(s))
	}
	return b.String()
}

// driveRootPath addresses an item by its path under the drive root, as
// /drives/{driveID}/root:/{path}:, which has no SDK request builder.
func driveRootPath(driveID, path string) string {
	return fmt.Sprintf("/drives/%s/root:/%s:", url.PathEscape(driveID), encodePathSegments(path))
}

func driveChildrenQuery(top int32) url.Values {
	return url.Values{
		"$orderby": {"name asc"},
		"$top":     {strconv.Itoa(int(top))},
	}
}

// driveConflictBehavior returns the @microsoft.graph.conflictBehavior value.
func driveConflictBehavior(replace bool) string {
	if replace {
		return "replace"
	}
	return "fail"
}

// listDriveItems fetches one collection of drive items.
func (c *Client) listDriveItems(ctx context.Context, action string, req apiRequest) ([]DriveItem, error) {
	var page *collectionPage[driveWireItem]
	if err := c.rest.do(ctx, req, &page); err != nil {
		return nil, scopeUpgradeError(action, err)
	}
	if page == nil {
		return nil, fmt.Errorf("%s: %w", action, errNilResponse)
	}
	result := make([]DriveItem, 0, len(page.Value))
	for i := range page.Value {
		result = append(result, driveItemFromWire(&page.Value[i]))
	}
	return result, nil
}

// driveItemRequest sends req and returns the drive item in the response.
func (c *Client) driveItemRequest(ctx context.Context, action string, req apiRequest) (*DriveItem, error) {
	var resp driveWireItem
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, scopeUpgradeError(action, err)
	}
	item := driveItemFromWire(&resp)
	return &item, nil
}

// ListDrives returns all drives for the current user.
func (c *Client) ListDrives(ctx context.Context) ([]DriveInfo, error) {
	var page *collectionPage[driveWireDrive]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: "/me/drives"}, &page); err != nil {
		return nil, scopeUpgradeError("listing drives", err)
	}
	if page == nil {
		return nil, fmt.Errorf("listing drives: %w", errNilResponse)
	}
	result := make([]DriveInfo, 0, len(page.Value))
	for i := range page.Value {
		result = append(result, driveInfoFromWire(&page.Value[i]))
	}
	return result, nil
}

// GetDrive returns details for a specific drive, or the default drive if driveID is empty.
func (c *Client) GetDrive(ctx context.Context, driveID string) (*DriveInfo, error) {
	path := "/me/drive"
	if driveID != "" {
		if e := validateID(driveID, "drive ID"); e != nil {
			return nil, e
		}
		path = drivePath(driveID)
	}
	var d driveWireDrive
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: path}, &d); err != nil {
		return nil, scopeUpgradeError("getting drive", err)
	}
	info := driveInfoFromWire(&d)
	return &info, nil
}

// ListDriveChildren returns items in a folder by item ID.
func (c *Client) ListDriveChildren(ctx context.Context, driveID, itemID string, top int32) ([]DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if itemID == "" {
		itemID = "root"
	}
	top = clampTop(top)
	return c.listDriveItems(ctx, "listing folder contents", apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID, "items", itemID, "children"),
		query:  driveChildrenQuery(top),
	})
}

// ListDriveChildrenByPath returns items in a folder by path.
func (c *Client) ListDriveChildrenByPath(ctx context.Context, driveID, path string, top int32) ([]DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateDrivePath(path); err != nil {
		return nil, err
	}
	clean := strings.Trim(path, "/")
	if clean == "" {
		return c.ListDriveChildren(ctx, driveID, "root", top)
	}
	top = clampTop(top)
	return c.listDriveItems(ctx, "listing folder contents", apiRequest{
		method: http.MethodGet,
		path:   driveRootPath(driveID, clean) + "/children",
		query:  driveChildrenQuery(top),
	})
}

// GetDriveItem returns metadata for a specific item.
func (c *Client) GetDriveItem(ctx context.Context, driveID, itemID string) (*DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return nil, err
	}
	return c.driveItemRequest(ctx, "getting item", apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID, "items", itemID),
	})
}

// SearchDrive searches for items matching a query.
func (c *Client) SearchDrive(ctx context.Context, driveID, query string, top int32) ([]DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if query == "" {
		return nil, fmt.Errorf("search query cannot be empty")
	}
	if len(query) > 1024 {
		return nil, fmt.Errorf("search query too long: %d characters (max 1024)", len(query))
	}
	if !safeDriveSearchQuery.MatchString(query) {
		return nil, fmt.Errorf("search query contains invalid characters")
	}
	top = clampTop(top)
	result, err := c.listDriveItems(ctx, "searching drive", apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID) + "/search(q='" + pathSegment(query) + "')",
	})
	if err != nil {
		return nil, err
	}
	// Limit results to top
	if int32(len(result)) > top {
		result = result[:top]
	}
	return result, nil
}

// RecentDriveItems returns recently accessed items.
func (c *Client) RecentDriveItems(ctx context.Context, driveID string) ([]DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	return c.listDriveItems(ctx, "getting recent items", apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID) + "/recent()",
	})
}

// SharedWithMeItems returns items shared with the current user.
func (c *Client) SharedWithMeItems(ctx context.Context, driveID string) ([]DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	return c.listDriveItems(ctx, "getting shared items", apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID) + "/sharedWithMe()",
	})
}

// DownloadDriveItem downloads file content by item ID.
// For large files, use GetDriveItem to get the DownloadURL and stream directly.
func (c *Client) DownloadDriveItem(ctx context.Context, driveID, itemID string) ([]byte, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return nil, err
	}
	resp, err := c.rest.send(ctx, apiRequest{
		method: http.MethodGet,
		path:   drivePath(driveID, "items", itemID, "content"),
		header: http.Header{"Accept": {"application/octet-stream, application/json"}},
	})
	if err != nil {
		return nil, scopeUpgradeError("downloading item", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	content, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, scopeUpgradeError("downloading item", err)
	}
	if len(content) == 0 {
		return nil, nil
	}
	return content, nil
}

// UploadSmallFile uploads a file under 4MB via simple PUT.
func (c *Client) UploadSmallFile(ctx context.Context, driveID, remotePath string, content []byte, replace bool) (*DriveItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateDrivePath(remotePath); err != nil {
		return nil, err
	}
	if content == nil {
		content = []byte{}
	}
	return c.driveItemRequest(ctx, "uploading file", apiRequest{
		method: http.MethodPut,
		path:   driveRootPath(driveID, strings.Trim(remotePath, "/")) + "/content?@microsoft.graph.conflictBehavior=" + driveConflictBehavior(replace),
		raw:    &rawBody{data: content, contentType: "application/octet-stream"},
	})
}

// CreateUploadSession creates a resumable upload session for large files (>= 4MB).
func (c *Client) CreateUploadSession(ctx context.Context, driveID, remotePath string, replace bool) (string, error) {
	if err := c.ensureWritable(); err != nil {
		return "", err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return "", err
	}
	if err := validateDrivePath(remotePath); err != nil {
		return "", err
	}
	type uploadableProperties struct {
		ConflictBehavior string `json:"@microsoft.graph.conflictBehavior"`
	}
	body := struct {
		Item uploadableProperties `json:"item"`
	}{Item: uploadableProperties{ConflictBehavior: driveConflictBehavior(replace)}}

	var session struct {
		UploadURL *string `json:"uploadUrl"`
	}
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodPost,
		path:   driveRootPath(driveID, strings.Trim(remotePath, "/")) + "/createUploadSession",
		body:   body,
	}, &session)
	if err != nil {
		return "", scopeUpgradeError("creating upload session", err)
	}
	if session.UploadURL == nil {
		return "", fmt.Errorf("upload session created but no upload URL returned")
	}
	return *session.UploadURL, nil
}

// CreateFolder creates a new folder under the given parent item ID.
func (c *Client) CreateFolder(ctx context.Context, driveID, parentItemID, folderName string) (*DriveItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if parentItemID == "" {
		parentItemID = "root"
	}
	if folderName == "" {
		return nil, fmt.Errorf("folder name cannot be empty")
	}
	body := struct {
		ODataType        string   `json:"@odata.type"`
		ConflictBehavior string   `json:"@microsoft.graph.conflictBehavior"`
		Name             string   `json:"name"`
		Folder           struct{} `json:"folder"`
	}{
		ODataType:        "#microsoft.graph.driveItem",
		ConflictBehavior: "fail",
		Name:             folderName,
	}
	return c.driveItemRequest(ctx, "creating folder", apiRequest{
		method: http.MethodPost,
		path:   drivePath(driveID, "items", parentItemID, "children"),
		body:   body,
	})
}

// CopyDriveItem initiates an async copy of an item to a new parent.
func (c *Client) CopyDriveItem(ctx context.Context, driveID, itemID, destParentID, newName string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return err
	}
	if err := validateID(destParentID, "destination parent ID"); err != nil {
		return err
	}

	body := struct {
		Name            string                 `json:"name,omitempty"`
		ParentReference driveWireItemReference `json:"parentReference"`
	}{
		Name:            newName,
		ParentReference: driveWireItemReference{DriveID: driveID, ID: destParentID},
	}
	// Graph answers 202 Accepted with a monitor URL in Location; the copy
	// itself finishes asynchronously.
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodPost,
		path:   drivePath(driveID, "items", itemID, "copy"),
		body:   body,
	}, nil)
	if err != nil {
		return scopeUpgradeError("copying item", err)
	}
	return nil
}

// MoveDriveItem moves or renames an item.
func (c *Client) MoveDriveItem(ctx context.Context, driveID, itemID, destParentID, newName string) (*DriveItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return nil, err
	}

	patch := struct {
		ODataType       string                  `json:"@odata.type"`
		Name            string                  `json:"name,omitempty"`
		ParentReference *driveWireItemReference `json:"parentReference,omitempty"`
	}{ODataType: "#microsoft.graph.driveItem", Name: newName}
	if destParentID != "" {
		if err := validateID(destParentID, "destination parent ID"); err != nil {
			return nil, err
		}
		patch.ParentReference = &driveWireItemReference{ID: destParentID}
	}

	return c.driveItemRequest(ctx, "moving item", apiRequest{
		method: http.MethodPatch,
		path:   drivePath(driveID, "items", itemID),
		body:   patch,
	})
}

// DeleteDriveItem deletes an item.
func (c *Client) DeleteDriveItem(ctx context.Context, driveID, itemID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return err
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: drivePath(driveID, "items", itemID)}, nil)
	if err != nil {
		return scopeUpgradeError("deleting item", err)
	}
	return nil
}

// CreateShareLink creates a sharing link for an item.
func (c *Client) CreateShareLink(ctx context.Context, driveID, itemID, linkType, scope string) (*ShareLink, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return nil, err
	}

	body := struct {
		Scope string `json:"scope"`
		Type  string `json:"type"`
	}{Scope: scope, Type: linkType}

	var perm struct {
		ID   string `json:"id"`
		Link *struct {
			Type   string `json:"type"`
			WebURL string `json:"webUrl"`
			Scope  string `json:"scope"`
		} `json:"link"`
	}
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodPost,
		path:   drivePath(driveID, "items", itemID, "createLink"),
		body:   body,
	}, &perm)
	if err != nil {
		return nil, scopeUpgradeError("creating share link", err)
	}

	link := &ShareLink{ID: perm.ID}
	if l := perm.Link; l != nil {
		link.LinkType = l.Type
		link.URL = l.WebURL
		link.Scope = l.Scope
	}
	return link, nil
}

// ListDriveItemVersions returns version history for an item.
func (c *Client) ListDriveItemVersions(ctx context.Context, driveID, itemID string) ([]DriveItemVersion, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "item ID"); err != nil {
		return nil, err
	}
	var page *collectionPage[driveWireVersion]
	err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: drivePath(driveID, "items", itemID, "versions")}, &page)
	if err != nil {
		return nil, scopeUpgradeError("listing versions", err)
	}
	if page == nil {
		return nil, fmt.Errorf("listing versions: %w", errNilResponse)
	}
	result := make([]DriveItemVersion, 0, len(page.Value))
	for _, v := range page.Value {
		result = append(result, driveVersionFromWire(v))
	}
	return result, nil
}

// ResolveItemByPath resolves a path to a DriveItem using the Graph API path syntax.
func (c *Client) ResolveItemByPath(ctx context.Context, driveID, path string) (*DriveItem, error) {
	if err := validateID(driveID, "drive ID"); err != nil {
		return nil, err
	}
	if err := validateDrivePath(path); err != nil {
		return nil, err
	}
	clean := strings.Trim(path, "/")
	target := driveRootPath(driveID, clean)
	if clean == "" {
		target = drivePath(driveID, "root")
	}
	return c.driveItemRequest(ctx, "resolving path", apiRequest{method: http.MethodGet, path: target})
}
