package tgdial

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"github.com/i-execute/GTG/internal/mask"
	"net"
	"strconv"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/turbo"
)

type Options struct {
	BigFile     bool
	TotalPart   int32
	SourceDC    int32
	FallbackKey []byte
	SourceSalt  [8]byte
	SourceTime  int64
	BotToken    string
}

type Dialer struct {
	source     *client.Client
	apiID      int
	apiHash    []byte
	endpoints  map[int32]string
	options    Options
	bridge     *client.Client
	bridgeKey  []byte
	bridgeSalt [8]byte
	bridgeTime int64
}

func New(source *client.Client, apiID int, apiHash []byte, endpoints map[int32]string, options Options) *Dialer {
	return &Dialer{source: source, apiID: apiID, apiHash: append([]byte(nil), apiHash...), endpoints: endpoints, options: options}
}

func callObj(ctx context.Context, cli *client.Client, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	res, err := cli.InvokeObject(ctx, name, fields)
	if err != nil {
		return nil, err
	}
	obj := res.Object()
	if obj == nil {
		return nil, client.ErrRPC
	}
	return obj, nil
}

func defaultRegistry() *tlpack.Registry {
	if reg := tlpack.Current(); reg != nil {
		return reg
	}
	return schema.BuiltinRegistry()
}

func (d *Dialer) ResolveFileDC(ctx context.Context) (int32, error) {
	var probe [8]byte
	if _, err := rand.Read(probe[:]); err != nil {
		return 0, err
	}
	fileID := int64(binary.BigEndian.Uint64(probe[:]))
	if fileID < 0 {
		fileID = -fileID
	}
	_, err := d.source.InvokeObject(ctx, mask.UploadSaveFilePart.String(), map[string]tlpack.Value{
		"file_id":   tlpack.VInt64(fileID),
		"file_part": tlpack.VInt32(0),
		"bytes":     tlpack.VBytes([]byte{0}),
	})
	if err == nil {
		return d.options.SourceDC, nil
	}
	var rpcErr *client.RPCError
	if errors.As(err, &rpcErr) && rpcErr.MigrateDC > 0 {
		return int32(rpcErr.MigrateDC), nil
	}
	return 0, err
}

func (d *Dialer) exportFor(ctx context.Context, source *client.Client, dc int32) (int64, []byte, error) {
	exported, err := callObj(ctx, source, mask.AuthExportAuthorization.String(), map[string]tlpack.Value{"dc_id": tlpack.VInt32(dc)})
	if err != nil {
		return 0, nil, err
	}
	exportIDValue, _ := exported.Field("id")
	exportID, ok := exportIDValue.Int64()
	if !ok {
		raw, _ := exportIDValue.Int32()
		exportID = int64(raw)
	}
	exportBytesValue, _ := exported.Field("bytes")
	exportBytes, _ := exportBytesValue.Bytes()
	return exportID, exportBytes, nil
}

func (d *Dialer) configFor(dc int32, endpoint string, authKey []byte, salt [8]byte, offset int64) client.Config {
	return client.Config{
		Endpoint:      endpoint,
		Transport:     client.Intermediate,
		AuthKey:       authKey,
		ServerSalt:    salt,
		TimeOffset:    offset,
		APIID:         d.apiID,
		APIHash:       d.apiHash,
		DeviceModel:   "GTG",
		SystemVersion: "Go",
		AppVersion:    "0.2-next",
		Language:      "en",
		DC:            int(dc),
	}
}

func (d *Dialer) ensureBridge(ctx context.Context, home int32) error {
	if d.bridge != nil {
		return nil
	}
	endpoint, ok := d.endpoints[home]
	if !ok {
		return turbo.ErrLanes
	}
	keyResult, err := bootstrap.CreateAuthKeyDC(ctx, endpoint, bootstrap.Intermediate, false, home)
	if err != nil {
		return err
	}
	config := d.configFor(home, endpoint, keyResult.AuthKey, keyResult.ServerSalt, keyResult.TimeOffset)
	connection, err := client.Dial(ctx, config)
	if err != nil {
		return err
	}
	_, err = connection.InvokeObject(ctx, mask.AuthImportBotAuthorization.String(), map[string]tlpack.Value{
		"flags":          tlpack.VInt32(0),
		"api_id":         tlpack.VInt32(int32(d.apiID)),
		"api_hash":       tlpack.VString(string(d.apiHash)),
		"bot_auth_token": tlpack.VString(d.options.BotToken),
	})
	if err != nil {
		_ = connection.Close()
		return err
	}
	d.bridge = connection
	d.bridgeKey = append([]byte(nil), keyResult.AuthKey...)
	d.bridgeSalt = keyResult.ServerSalt
	d.bridgeTime = keyResult.TimeOffset
	return nil
}

func (d *Dialer) DialFileDC(ctx context.Context, dc int32) (turbo.FileClient, error) {
	endpoint, ok := d.endpoints[dc]
	if !ok {
		return nil, turbo.ErrLanes
	}
	exportID, exportBytes, err := d.exportFor(ctx, d.source, dc)
	if err != nil {
		var rpcErr *client.RPCError
		if !errors.As(err, &rpcErr) {
			return nil, err
		}
		switch {
		case rpcErr.MigrateDC > 0:
			home := int32(rpcErr.MigrateDC)
			if err := d.ensureBridge(ctx, home); err != nil {
				return nil, err
			}
			if dc == home {
				return d.openLane(ctx, dc, endpoint, d.bridgeKey, d.bridgeSalt, d.bridgeTime, 0, nil)
			}
			exportID, exportBytes, err = d.exportFor(ctx, d.bridge, dc)
			if err != nil {
				return nil, err
			}
		case rpcErr.Message == "DC_ID_INVALID":
			if dc != d.options.SourceDC || len(d.options.FallbackKey) != 256 {
				return nil, err
			}
			return d.openLane(ctx, dc, endpoint, d.options.FallbackKey, d.options.SourceSalt, d.options.SourceTime, 0, nil)
		default:
			return nil, err
		}
	}
	keyResult, err := bootstrap.CreateAuthKeyDC(ctx, endpoint, bootstrap.Intermediate, false, dc)
	if err != nil {
		return nil, err
	}
	return d.openLane(ctx, dc, endpoint, keyResult.AuthKey, keyResult.ServerSalt, keyResult.TimeOffset, exportID, exportBytes)
}

func (d *Dialer) openLane(ctx context.Context, dc int32, endpoint string, authKey []byte, salt [8]byte, offset int64, exportID int64, exportBytes []byte) (turbo.FileClient, error) {
	config := d.configFor(dc, endpoint, authKey, salt, offset)
	connection, err := client.Dial(ctx, config)
	if err != nil {
		return nil, err
	}
	if exportBytes != nil {
		_, err = connection.InvokeObject(ctx, mask.AuthImportAuthorization.String(), map[string]tlpack.Value{
			"id":    tlpack.VInt64(exportID),
			"bytes": tlpack.VBytes(exportBytes),
		})
		if err != nil {
			_ = connection.Close()
			return nil, err
		}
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
	name := mask.UploadSaveFilePart.String()
	if c.options.BigFile {
		name = mask.UploadSaveBigFilePart.String()
		fields["file_total_parts"] = tlpack.VInt32(c.options.TotalPart)
	}
	_, err := c.connection.InvokeObject(ctx, name, fields)
	return err
}

func (c *fileClient) ReadPart(ctx context.Context, ref []byte, offset int64, limit int32) ([]byte, error) {
	reg := c.connection.ActiveRegistry()
	if reg == nil {
		reg = defaultRegistry()
	}
	location, _, err := tlpack.DecodeWith(reg, ref, tlpack.DefaultLimits())
	if err != nil {
		return nil, err
	}
	result, err := callObj(ctx, c.connection, mask.UploadGetFile.String(), map[string]tlpack.Value{
		"location": tlpack.VObject(location),
		"offset":   tlpack.VInt64(offset),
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
	reg := defaultRegistry()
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
	return tlpack.FromDynamic(defaultRegistry(), value)
}

func Endpoint(address string, port uint16) string {
	return net.JoinHostPort(address, strconv.Itoa(int(port)))
}
