package entities

import "github.com/i-execute/GTG/tlpack"

func (x *Cache) IngestObject(value *tlpack.Object) error {
	if x == nil || value == nil {
		return ErrEntity
	}
	return x.ingestObject(value)
}

func (x *Cache) ingestObject(value *tlpack.Object) error {
	if entity, ok := objectEntity(value); ok {
		if previous, exists := x.GetID(entity.ID); exists && entity.Min {
			if entity.AccessHash == 0 {
				entity.AccessHash = previous.AccessHash
			}
			if entity.Username == "" {
				entity.Username = previous.Username
			}
			if entity.Phone == "" {
				entity.Phone = previous.Phone
			}
		}
		if err := x.Put(entity); err != nil {
			return err
		}
	}
	var walk func(value tlpack.Value) error
	walk = func(value tlpack.Value) error {
		if nested, ok := value.Object(); ok {
			return x.ingestObject(nested)
		}
		if list, ok := value.List(); ok {
			for _, item := range list {
				if err := walk(item); err != nil {
					return err
				}
			}
		}
		return nil
	}
	var failure error
	value.EachField(func(name string, field tlpack.Value) bool {
		if err := walk(field); err != nil {
			failure = err
			return false
		}
		return true
	})
	return failure
}

func objectEntity(value *tlpack.Object) (Entity, bool) {
	plan := value.Plan()
	if plan == nil {
		return Entity{}, false
	}
	kind := Kind(0)
	switch plan.Name {
	case "user":
		kind = User
	case "chat":
		kind = Chat
	case "channel":
		kind = Channel
	default:
		return Entity{}, false
	}
	idValue, ok := value.Field("id")
	if !ok {
		return Entity{}, false
	}
	id, ok := idValue.Int64()
	if !ok || id == 0 {
		return Entity{}, false
	}
	entity := Entity{ID: id, Kind: kind}
	if hash, ok := value.Field("access_hash"); ok {
		entity.AccessHash, _ = hash.Int64()
	}
	if name, ok := value.Field("username"); ok {
		entity.Username, _ = name.String()
	}
	if phone, ok := value.Field("phone"); ok {
		entity.Phone, _ = phone.String()
	}
	if flag, ok := value.Field("min"); ok {
		entity.Min, _ = flag.True()
	}
	return entity, true
}
