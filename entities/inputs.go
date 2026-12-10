package entities

import "github.com/i-execute/GTG/tlpack"

func InputPeerObject(value Entity) (*tlpack.Object, error) {
	if !valid(value) {
		return nil, ErrEntity
	}
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrEntity
	}
	switch value.Kind {
	case User:
		if value.AccessHash == 0 {
			return nil, ErrEntity
		}
		plan, ok := reg.PlanByName("inputPeerUser")
		if !ok {
			return nil, ErrEntity
		}
		obj := tlpack.NewObject(plan)
		obj.Set("user_id", tlpack.VInt64(value.ID))
		obj.Set("access_hash", tlpack.VInt64(value.AccessHash))
		return obj, nil
	case Chat:
		plan, ok := reg.PlanByName("inputPeerChat")
		if !ok {
			return nil, ErrEntity
		}
		obj := tlpack.NewObject(plan)
		obj.Set("chat_id", tlpack.VInt64(value.ID))
		return obj, nil
	case Channel:
		if value.AccessHash == 0 {
			return nil, ErrEntity
		}
		plan, ok := reg.PlanByName("inputPeerChannel")
		if !ok {
			return nil, ErrEntity
		}
		obj := tlpack.NewObject(plan)
		obj.Set("channel_id", tlpack.VInt64(value.ID))
		obj.Set("access_hash", tlpack.VInt64(value.AccessHash))
		return obj, nil
	}
	return nil, ErrEntity
}
