package pole

import "reflect"

func cloneStruct[T any](src *T) *T {
	if src == nil {
		return nil
	}
	cloned := cloneValue(reflect.ValueOf(src).Elem())
	out := cloned.Interface().(T)
	return &out
}

func cloneValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}

	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		cloned := reflect.New(v.Type().Elem())
		cloned.Elem().Set(cloneAssignable(v.Elem(), cloned.Elem()))
		return cloned
	case reflect.Interface:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		cloned := cloneValue(v.Elem())
		out := reflect.New(v.Type()).Elem()
		if cloned.IsValid() && cloned.Type().AssignableTo(v.Type()) {
			out.Set(cloned)
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		for i := 0; i < v.NumField(); i++ {
			dst := out.Field(i)
			src := v.Field(i)
			if !dst.CanSet() || !src.CanInterface() {
				continue
			}
			dst.Set(cloneAssignable(src, dst))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(cloneAssignable(v.Index(i), out.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(cloneAssignable(v.Index(i), out.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, key := range v.MapKeys() {
			clonedKey := cloneAssignable(key, reflect.New(key.Type()).Elem())
			clonedVal := cloneValue(v.MapIndex(key))
			if clonedVal.IsValid() && clonedVal.Type().AssignableTo(v.Type().Elem()) {
				out.SetMapIndex(clonedKey, clonedVal)
			}
		}
		return out
	default:
		return v
	}
}

func cloneAssignable(src, dst reflect.Value) reflect.Value {
	cloned := cloneValue(src)
	if cloned.IsValid() && cloned.Type().AssignableTo(dst.Type()) {
		return cloned
	}
	if src.IsValid() && src.Type().AssignableTo(dst.Type()) {
		return src
	}
	return reflect.Zero(dst.Type())
}
