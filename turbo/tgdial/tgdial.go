package tgdial

import (
	"context"
	"net"
	"strconv"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/turbo"
)

type Options struct {
	BigFile   bool
	TotalPart int32
}

type Dialer struct {
	source    *client.Client
	apiID     int
	apiHash   []byte
	endpoints map[int32]string
	options   Options
}

func New(source *client.Client, apiID int, apiHash []byte, endpoints map[int32]string, options Options) *Dialer {
	return &Dialer{source: source, apiID: apiID, apiHash: append([]byte(nil), apiHash...), endpoints: endpoints, options: options}
}

func (d *Dialer) DialFileDC(ctx context.Context, dc int32) (turbo.FileClient, error) {
	endpoint, ok := d.endpoints[dc]
	if !ok {
		return nil, turbo.ErrLanes
	}
	exported, err := d.source.CallObject(ctx, "auth.exportAuthorization", map[string]tlpack.Value{"id": tlpack.VInt32(dc)})
	if err != nil {
		return nil, err
	}
	exportIDValue, _ := exported.Field("id")
	exportID, _ := exportIDValue.Int32()
	exportBytesValue, _ := exported.Field("bytes")
	exportBytes, _ := exportBytesValue.Bytes()
	keyResult, err := bootstrap.CreateAuthKeyDC(ctx, endpoint, bootstrap.Intermediate, false, dc)
	if err != nil {
		return nil, err
	}
	config := client.Config{
		Endpoint:      endpoint,
		Transport:     client.Intermediate,
		AuthKey:       append([]byte(nil), keyResult.AuthKey...),
		ServerSalt:    keyResult.ServerSalt,
		TimeOffset:    keyResult.TimeOffset,
		APIID:         d.apiID,
		APIHash:       d.apiHash,
		DeviceModel:   "GTG",
		SystemVersion: "Go",
		AppVersion:    "0.2-next",
		Language:      "en",
		DC:            int(dc),
	}
	connection, err := client.Dial(ctx, config)
	if err != nil {
		return nil, err
	}
	_, err = connection.CallObject(ctx, "auth.importAuthorization", map[string]tlpack.Value{
		"id":    tlpack.VInt32(exportID),
		"bytes": tlpack.VBytes(exportBytes),
	})
	if err != nil {
		_ = connection.Close()
		return nil, err
	}
	return &fileClient{connection: connection, options: d.options}, nil
}

type fileClient struct {
	connection *client.Client
	options    Options
}

func (c *fileClient) SavePart(ctx context.Context, fileID int64, part int32, data []byte) error {
	fields := map[string]tlpack.Value{
		"file_id":   tlpack.VInt64(fileID),
		"file_part": tlpack.VInt32(part),
		"bytes":     tlpack.VBytes(data),
	}
	name := "upload.saveFilePart"
	if c.options.BigFile {
		name = "upload.saveBigFilePart"
		fields["file_total_parts"] = tlpack.VInt32(c.options.TotalPart)
	}
	_, err := c.connection.CallObject(ctx, name, fields)
	return err
}

func (c *fileClient) ReadPart(ctx context.Context, ref []byte, offset int64, limit int32) ([]byte, error) {
	location, _, err := tlpack.Decode(ref, tlpack.Limits{})
	if err != nil {
		return nil, err
	}
	result, err := c.connection.CallObject(ctx, "upload.getFile", map[string]tlpack.Value{
		"location": tlpack.VObject(location),
		"offset":   tlpack.VInt32(int32(offset)),
		"limit":    tlpack.VInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	raw, _ := result.Field("bytes")
	data, ok := raw.Bytes()
	if !ok {
		return nil, turbo.ErrPart
	}
	return data, nil
}

func (c *fileClient) Close() error {
	return c.connection.Close()
}

func DocumentRef(id, accessHash int64, fileReference []byte) ([]byte, error) {
	reg := tlpack.Current()
	plan, ok := reg.PlanByName("inputDocumentFileLocation")
	if !ok {
		return nil, turbo.ErrPart
	}
	location := tlpack.NewObject(plan)
	location.Set("id", tlpack.VInt64(id))
	location.Set("access_hash", tlpack.VInt64(accessHash))
	location.Set("file_reference", tlpack.VBytes(fileReference))
	location.Set("thumb_size", tlpack.VString(""))
	return tlpack.Encode(location)
}

func UploadedFileFields(fileID int64, partCount int32, name, mime string, big bool) tl.Dynamic {
	file := tl.Dynamic{Name: "inputFile", Fields: map[string]any{
		"id":           fileID,
		"parts":        partCount,
		"name":         name,
		"md5_checksum": "",
	}}
	if big {
		file = tl.Dynamic{Name: "inputFileBig", Fields: map[string]any{
			"id":    fileID,
			"parts": partCount,
			"name":  name,
		}}
	}
	return tl.Dynamic{Name: "inputMediaUploadedDocument", Fields: map[string]any{
		"flags":     int32(0),
		"file":      file,
		"mime_type": mime,
		"attributes": []any{tl.Dynamic{Name: "documentAttributeFilename", Fields: map[string]any{
			"file_name": name,
		}}},
	}}
}

func MediaObject(value tl.Dynamic) (*tlpack.Object, error) {
	reg := tlpack.Current()
	return tlpack.FromDynamic(reg, value)
}

func Endpoint(address string, port uint16) string {
	return net.JoinHostPort(address, strconv.Itoa(int(port)))
}
