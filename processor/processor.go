package processor

import (
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/Leoj030/go-luau/luau"
	"github.com/Leoj030/go-luau/vm"
)

var (
	anyType          = reflect.TypeOf((*any)(nil)).Elem()
	errorType        = reflect.TypeOf((*error)(nil)).Elem()
	valueType        = reflect.TypeOf((*vm.Value)(nil))
	luauFuncType     = reflect.TypeOf(luau.Func(nil))
	luauCClosureType = reflect.TypeOf(luau.CClosure{})
)

const maxConversionDepth = 64

type ModuleProvider interface {
	LuauMembers() map[string]any
}

type interfaceAdapter func(*vm.Value) (reflect.Value, error)

type Registry struct {
	mu                sync.RWMutex
	modules           map[string]map[string]any
	userdataTypes     map[reflect.Type]bool
	interfaceAdapters map[reflect.Type]interfaceAdapter
}

func NewRegistry() *Registry {
	return &Registry{
		modules:           make(map[string]map[string]any),
		userdataTypes:     make(map[reflect.Type]bool),
		interfaceAdapters: make(map[reflect.Type]interfaceAdapter),
	}
}

func (r *Registry) Register(name string, library any) error {
	if r == nil {
		return errors.New("processor: nil registry")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("processor: module name cannot be empty")
	}
	if !strings.HasPrefix(name, "@") || strings.ContainsRune(name, '\x00') {
		return fmt.Errorf("processor: Luau module path %q must start with @ and contain no NUL bytes", name)
	}

	module, err := r.Expose(library)
	if err != nil {
		return fmt.Errorf("processor: expose %q: %w", name, err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for registered := range r.modules {
		if strings.EqualFold(registered, name) {
			return fmt.Errorf("processor: module %q conflicts with registered module %q", name, registered)
		}
	}
	r.modules[name] = module
	return nil
}

func (r *Registry) Require(name string) (any, error) {
	if r == nil {
		return nil, errors.New("processor: nil registry")
	}
	r.mu.RLock()
	module, exists := r.modules[name]
	r.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf("module %q is not registered", name)
	}
	return module, nil
}

func (r *Registry) Install(v *vm.VM) error {
	if v == nil {
		return errors.New("processor: cannot install into a nil VM")
	}
	if r == nil {
		return errors.New("processor: nil registry")
	}

	r.mu.RLock()
	names := make([]string, 0, len(r.modules))
	for name := range r.modules {
		names = append(names, name)
	}
	sort.Strings(names)
	modules := make(map[string]map[string]any, len(names))
	for _, name := range names {
		modules[name] = r.modules[name]
	}
	r.mu.RUnlock()

	for _, name := range names {
		if !strings.HasPrefix(name, "@") {
			return fmt.Errorf("processor: native require module path %q must start with @", name)
		}
		if err := v.Module(name, modules[name]); err != nil {
			return fmt.Errorf("processor: register Luau module %q: %w", name, err)
		}
	}
	return nil
}

func (r *Registry) InstallWithRequire(v *vm.VM, modules fs.FS) error {
	if v == nil {
		return errors.New("processor: cannot install into a nil VM")
	}
	if modules == nil {
		return errors.New("processor: require filesystem cannot be nil")
	}
	if err := v.EnableRequire(modules); err != nil {
		return fmt.Errorf("processor: enable native require: %w", err)
	}
	return r.Install(v)
}

func Expose(value any) (map[string]any, error) {
	return NewRegistry().Expose(value)
}

func (r *Registry) Expose(value any) (map[string]any, error) {
	if r == nil {
		return nil, errors.New("processor: nil registry")
	}
	if value == nil {
		return nil, errors.New("processor: cannot expose nil")
	}

	reflected := reflect.ValueOf(value)
	if reflected.IsValid() && reflected.CanInterface() {
		if provider, ok := reflected.Interface().(ModuleProvider); ok {
			return r.convertMap(provider.LuauMembers(), make(map[objectVisit]bool), 0)
		}
	}

	converted, err := r.convertValue(reflected, make(map[objectVisit]bool), 0)
	if err != nil {
		return nil, err
	}
	module, ok := converted.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("processor: expected a struct or string-keyed map, got %T", converted)
	}
	return module, nil
}

func RegisterUserdata[T any](registry *Registry, runtime *vm.VM, name string) error {
	return RegisterUserdataWithSpec[T](registry, runtime, vm.TypeSpec{Name: name})
}

func RegisterUserdataWithSpec[T any](registry *Registry, runtime *vm.VM, spec vm.TypeSpec) error {
	if registry == nil {
		return errors.New("processor: nil registry")
	}
	if runtime == nil {
		return errors.New("processor: nil VM")
	}

	typ := reflect.TypeOf((*T)(nil)).Elem()
	if typ.Kind() != reflect.Pointer || typ.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("processor: userdata type must be a pointer to a struct, got %s", typ)
	}
	if spec.Name == "" {
		spec.Name = typ.Elem().Name()
		if spec.Name == "" {
			spec.Name = typ.String()
		}
	}

	methods := make(map[string]any)
	for name, method := range spec.Methods {
		methodValue := reflect.ValueOf(method)
		if methodValue.IsValid() && methodValue.Kind() == reflect.Func {
			wrapped, err := registry.wrapCallable(methodValue)
			if err != nil {
				return fmt.Errorf("processor: custom userdata method %s: %w", name, err)
			}
			methods[name] = wrapped
		} else {
			methods[name] = method
		}
	}

	for i := 0; i < typ.NumMethod(); i++ {
		method := typ.Method(i)
		wrapped, err := registry.wrapCallable(method.Func)
		if err != nil {
			return fmt.Errorf("processor: userdata method %s: %w", method.Name, err)
		}
		methods[lowerCamel(method.Name)] = wrapped
	}

	for i := 0; i < typ.Elem().NumField(); i++ {
		fieldInfo := typ.Elem().Field(i)
		if !fieldInfo.IsExported() {
			continue
		}
		fieldName, include := exportedFieldName(fieldInfo)
		if !include || !isSupportedFieldType(fieldInfo.Type) {
			continue
		}

		getterName := "get" + upperFirst(fieldName)
		setterName := "set" + upperFirst(fieldName)

		getterType := reflect.FuncOf([]reflect.Type{typ}, []reflect.Type{fieldInfo.Type}, false)
		getter := reflect.MakeFunc(getterType, func(args []reflect.Value) []reflect.Value {
			return []reflect.Value{args[0].Elem().Field(i)}
		})
		wrappedGetter, err := registry.wrapCallable(getter)
		if err != nil {
			return fmt.Errorf("processor: userdata field %s getter: %w", fieldInfo.Name, err)
		}
		if _, exists := methods[getterName]; !exists {
			methods[getterName] = wrappedGetter
		}

		setterType := reflect.FuncOf([]reflect.Type{typ, fieldInfo.Type}, []reflect.Type{errorType}, false)
		setter := reflect.MakeFunc(setterType, func(args []reflect.Value) []reflect.Value {
			args[0].Elem().Field(i).Set(args[1])
			return []reflect.Value{reflect.Zero(errorType)}
		})
		wrappedSetter, err := registry.wrapCallable(setter)
		if err != nil {
			return fmt.Errorf("processor: userdata field %s setter: %w", fieldInfo.Name, err)
		}
		if _, exists := methods[setterName]; !exists {
			methods[setterName] = wrappedSetter
		}
	}

	meta := make(map[string]any, len(spec.Meta))
	for name, method := range spec.Meta {
		methodValue := reflect.ValueOf(method)
		if methodValue.IsValid() && methodValue.Kind() == reflect.Func {
			wrapped, err := registry.wrapCallable(methodValue)
			if err != nil {
				return fmt.Errorf("processor: userdata metamethod %s: %w", name, err)
			}
			meta[name] = wrapped
		} else {
			meta[name] = method
		}
	}

	registeredSpec := vm.TypeSpec{Name: spec.Name, Methods: methods, Meta: meta}
	registry.mu.Lock()
	if registry.userdataTypes[typ] {
		registry.mu.Unlock()
		return fmt.Errorf("processor: userdata type %s is already registered", typ)
	}

	registry.userdataTypes[typ] = true
	registry.mu.Unlock()

	if err := vm.RegisterType[T](runtime, registeredSpec); err != nil {
		registry.mu.Lock()
		delete(registry.userdataTypes, typ)
		registry.mu.Unlock()
		return err
	}
	return nil
}

func RegisterInterface[T any](registry *Registry, adapter func(*vm.Value) (T, error)) error {
	if registry == nil {
		return errors.New("processor: nil registry")
	}
	if adapter == nil {
		return errors.New("processor: nil interface adapter")
	}

	typ := reflect.TypeOf((*T)(nil)).Elem()
	if typ.Kind() != reflect.Interface || typ.NumMethod() == 0 {
		return fmt.Errorf("processor: %s must be a non-empty interface", typ)
	}

	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.interfaceAdapters[typ]; exists {
		return fmt.Errorf("processor: adapter for %s is already registered", typ)
	}

	registry.interfaceAdapters[typ] = func(value *vm.Value) (reflect.Value, error) {
		adapted, err := adapter(value)
		if err != nil {
			return reflect.Value{}, err
		}
		result := reflect.ValueOf(adapted)
		if !result.IsValid() {
			return reflect.Zero(typ), nil
		}
		if (result.Kind() == reflect.Pointer || result.Kind() == reflect.Map ||
			result.Kind() == reflect.Slice || result.Kind() == reflect.Func ||
			result.Kind() == reflect.Interface) && result.IsNil() {
			return reflect.Zero(typ), nil
		}
		if !result.Type().AssignableTo(typ) {
			return reflect.Value{}, fmt.Errorf("adapter returned %s, which does not implement %s", result.Type(), typ)
		}
		return result, nil
	}
	return nil
}

type objectVisit struct {
	typ reflect.Type
	ptr uintptr
}

func (r *Registry) convertValue(value reflect.Value, visiting map[objectVisit]bool, depth int) (any, error) {
	if depth > maxConversionDepth {
		return nil, fmt.Errorf("processor: value nesting exceeds %d levels", maxConversionDepth)
	}
	if !value.IsValid() {
		return nil, nil
	}

	for value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil, nil
		}
		value = value.Elem()
	}

	if value.Kind() == reflect.Pointer && value.IsNil() {
		return nil, nil
	}
	if value.Type() == valueType || value.Type() == luauFuncType || value.Type() == luauCClosureType {
		return value.Interface(), nil
	}
	if value.CanInterface() && r.isUserdataType(value.Type()) {
		return value.Interface(), nil
	}
	if value.CanInterface() {
		if provider, ok := value.Interface().(ModuleProvider); ok {
			return r.convertMap(provider.LuauMembers(), visiting, depth+1)
		}
	}

	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return nil, nil
		}
		if value.Elem().Kind() == reflect.Struct {
			return r.exposeObject(value, visiting, depth+1)
		}
		return r.convertValue(value.Elem(), visiting, depth+1)

	case reflect.Struct:
		object := reflect.New(value.Type())
		object.Elem().Set(value)
		return r.exposeObject(object, visiting, depth+1)

	case reflect.Map:
		if value.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("processor: maps must have string keys, got %s", value.Type())
		}
		return r.convertMap(value.Interface(), visiting, depth+1)

	case reflect.Slice, reflect.Array:
		if value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Uint8 {
			return value.Interface(), nil
		}
		result := make([]any, value.Len())
		for i := 0; i < value.Len(); i++ {
			converted, err := r.convertValue(value.Index(i), visiting, depth+1)
			if err != nil {
				return nil, fmt.Errorf("slice index %d: %w", i, err)
			}
			result[i] = converted
		}
		return result, nil

	case reflect.Func:
		return r.wrapCallable(value)

	case reflect.Chan, reflect.Complex64, reflect.Complex128, reflect.Invalid,
		reflect.UnsafePointer:
		return nil, fmt.Errorf("processor: unsupported Go value type %s", value.Type())

	default:
		if value.CanInterface() {
			return value.Interface(), nil
		}
		return nil, fmt.Errorf("processor: cannot expose Go value of type %s", value.Type())
	}
}

func (r *Registry) convertMap(input any, visiting map[objectVisit]bool, depth int) (map[string]any, error) {
	value := reflect.ValueOf(input)
	if !value.IsValid() || value.Kind() != reflect.Map || value.Type().Key().Kind() != reflect.String {
		return nil, fmt.Errorf("processor: module members must be a string-keyed map")
	}
	if depth > maxConversionDepth {
		return nil, fmt.Errorf("processor: value nesting exceeds %d levels", maxConversionDepth)
	}

	result := make(map[string]any, value.Len())
	iter := value.MapRange()
	for iter.Next() {
		converted, err := r.convertValue(iter.Value(), visiting, depth+1)
		if err != nil {
			return nil, fmt.Errorf("module member %q: %w", iter.Key().String(), err)
		}
		result[iter.Key().String()] = converted
	}
	return result, nil
}

func (r *Registry) exposeObject(object reflect.Value, visiting map[objectVisit]bool, depth int) (map[string]any, error) {
	if object.Kind() != reflect.Pointer || object.IsNil() || object.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("processor: expected a pointer to a struct, got %s", object.Type())
	}
	key := objectVisit{typ: object.Type(), ptr: object.Pointer()}
	if visiting[key] {
		return nil, nil
	}
	visiting[key] = true
	defer delete(visiting, key)

	structValue := object.Elem()
	result := make(map[string]any)
	for i := 0; i < structValue.NumField(); i++ {
		fieldInfo := structValue.Type().Field(i)
		if !fieldInfo.IsExported() {
			continue
		}
		name, include := exportedFieldName(fieldInfo)
		if !include {
			continue
		}

		field := structValue.Field(i)
		converted, err := r.convertValue(field, visiting, depth+1)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", fieldInfo.Name, err)
		}
		result[name] = converted

		if field.CanSet() && isSupportedFieldType(field.Type()) {
			stem := upperFirst(name)
			getterType := reflect.FuncOf(nil, []reflect.Type{field.Type()}, false)
			getter := reflect.MakeFunc(getterType, func([]reflect.Value) []reflect.Value {
				return []reflect.Value{field}
			})
			wrappedGetter, err := r.wrapCallable(getter)
			if err != nil {
				return nil, fmt.Errorf("field %s getter: %w", fieldInfo.Name, err)
			}
			result["get"+stem] = wrappedGetter

			setterType := reflect.FuncOf([]reflect.Type{field.Type()}, []reflect.Type{errorType}, false)
			setter := reflect.MakeFunc(setterType, func(args []reflect.Value) []reflect.Value {
				field.Set(args[0])
				return []reflect.Value{reflect.Zero(errorType)}
			})
			wrappedSetter, err := r.wrapCallable(setter)
			if err != nil {
				return nil, fmt.Errorf("field %s setter: %w", fieldInfo.Name, err)
			}
			result["set"+stem] = wrappedSetter
		}
	}

	for i := 0; i < object.Type().NumMethod(); i++ {
		method := object.Type().Method(i)
		wrapped, err := r.wrapCallable(object.Method(i))
		if err != nil {
			return nil, fmt.Errorf("method %s: %w", method.Name, err)
		}
		result[lowerCamel(method.Name)] = wrapped
	}
	return result, nil
}

func (r *Registry) isUserdataType(typ reflect.Type) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.userdataTypes[typ]
}

func exportedFieldName(field reflect.StructField) (string, bool) {
	tag := field.Tag.Get("luau")
	if tag == "-" {
		return "", false
	}
	name := strings.Split(tag, ",")[0]
	if name != "" {
		return name, true
	}
	return lowerCamel(field.Name), true
}

func isSupportedFieldType(valueType reflect.Type) bool {
	switch valueType.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64, reflect.Interface,
		reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
		return true
	default:
		return false
	}
}

type callbackErrorState struct {
	mu  sync.Mutex
	err error
}

func (state *callbackErrorState) set(err error) {
	if err == nil {
		return
	}
	state.mu.Lock()
	if state.err == nil {
		state.err = err
	}
	state.mu.Unlock()
}

func (state *callbackErrorState) get() error {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.err
}

func (r *Registry) wrapCallable(function reflect.Value) (any, error) {
	if !function.IsValid() || function.Kind() != reflect.Func || function.IsNil() {
		return nil, errors.New("processor: expected a non-nil Go function")
	}

	sourceType := function.Type()
	for i := 0; i < sourceType.NumOut(); i++ {
		if sourceType.Out(i) == errorType && i != sourceType.NumOut()-1 {
			return nil, errors.New("processor: error must be the final Go return value")
		}
	}

	hasError := sourceType.NumOut() > 0 && sourceType.Out(sourceType.NumOut()-1) == errorType
	valueCount := sourceType.NumOut()
	if hasError {
		valueCount--
	}

	inputs := make([]reflect.Type, sourceType.NumIn())
	for i := range inputs {
		inputType := sourceType.In(i)
		if sourceType.IsVariadic() && i == sourceType.NumIn()-1 {
			element := inputType.Elem()
			if element.Kind() == reflect.Func || isNonEmptyInterface(element) {
				return nil, fmt.Errorf("processor: variadic callbacks and interface parameters are not supported (%s)", inputType)
			}
			inputs[i] = inputType
			continue
		}
		if inputType.Kind() == reflect.Func || isNonEmptyInterface(inputType) {
			inputs[i] = valueType
			continue
		}
		inputs[i] = inputType
	}

	outputs := make([]reflect.Type, valueCount, valueCount+1)
	for i := range outputs {
		outputs[i] = anyType
	}
	outputs = append(outputs, errorType)

	wrapperType := reflect.FuncOf(inputs, outputs, sourceType.IsVariadic())
	wrapper := reflect.MakeFunc(wrapperType, func(args []reflect.Value) (results []reflect.Value) {
		results = make([]reflect.Value, len(outputs))
		for i := range results {
			results[i] = reflect.Zero(outputs[i])
		}

		defer func() {
			if recovered := recover(); recovered != nil {
				results = errorResults(outputs, fmt.Errorf("Go library panic: %v", recovered))
			}
		}()

		callbackErrors := &callbackErrorState{}
		callArgs := make([]reflect.Value, len(args))
		fixed := len(args)
		if sourceType.IsVariadic() {
			fixed--
		}

		for i := 0; i < fixed; i++ {
			targetType := sourceType.In(i)
			if targetType.Kind() == reflect.Func {
				callbackValue := valueFromReflect(args[i])
				callArgs[i] = r.makeGoCallback(callbackValue, targetType, callbackErrors)
			} else if isNonEmptyInterface(targetType) {
				callbackValue := valueFromReflect(args[i])
				adapted, err := r.adaptInterface(targetType, callbackValue)
				if err != nil {
					return errorResults(outputs, fmt.Errorf("argument %d (%s): %w", i+1, targetType, err))
				}
				callArgs[i] = adapted
			} else {
				callArgs[i] = args[i]
			}
		}

		if sourceType.IsVariadic() {
			callArgs[len(callArgs)-1] = args[len(args)-1]
		}

		var returned []reflect.Value
		if sourceType.IsVariadic() {
			returned = function.CallSlice(callArgs)
		} else {
			returned = function.Call(callArgs)
		}

		if hasError && !returned[len(returned)-1].IsNil() {
			return errorResults(outputs, returned[len(returned)-1].Interface().(error))
		}
		if callbackErr := callbackErrors.get(); callbackErr != nil {
			return errorResults(outputs, callbackErr)
		}

		for i := 0; i < valueCount; i++ {
			converted, err := r.convertValue(returned[i], make(map[objectVisit]bool), 0)
			if err != nil {
				return errorResults(outputs, fmt.Errorf("convert Go result %d: %w", i+1, err))
			}
			results[i] = toInterfaceValue(converted)
		}
		return results
	})
	return wrapper.Interface(), nil
}

func (r *Registry) adaptInterface(target reflect.Type, value *vm.Value) (reflect.Value, error) {
	if value == nil || value.IsNil() {
		return reflect.Zero(target), nil
	}
	r.mu.RLock()
	adapter := r.interfaceAdapters[target]
	r.mu.RUnlock()
	if adapter == nil {
		return reflect.Value{}, fmt.Errorf("no adapter registered for %s", target)
	}
	return adapter(value)
}

func isNonEmptyInterface(typ reflect.Type) bool {
	return typ.Kind() == reflect.Interface && typ.NumMethod() > 0
}

func valueFromReflect(value reflect.Value) *vm.Value {
	if !value.IsValid() || value.IsNil() {
		return nil
	}
	result, _ := value.Interface().(*vm.Value)
	return result
}

func (r *Registry) makeGoCallback(luaFunction *vm.Value, callbackType reflect.Type, callbackErrors *callbackErrorState) reflect.Value {
	if luaFunction == nil || luaFunction.IsNil() {
		return reflect.Zero(callbackType)
	}

	return reflect.MakeFunc(callbackType, func(args []reflect.Value) (outputs []reflect.Value) {
		outputs = make([]reflect.Value, callbackType.NumOut())
		for i := range outputs {
			outputs[i] = reflect.Zero(callbackType.Out(i))
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				err := fmt.Errorf("panic in Luau callback: %v", recovered)
				callbackErrors.set(err)
				outputs = callbackErrorResults(callbackType, outputs, err)
			}
		}()

		luaArgs := make([]any, 0, len(args))
		for i, arg := range args {
			if callbackType.IsVariadic() && i == len(args)-1 {
				for item := 0; item < arg.Len(); item++ {
					converted, err := r.convertValue(arg.Index(item), make(map[objectVisit]bool), 0)
					if err != nil {
						callbackErrors.set(err)
						return callbackErrorResults(callbackType, outputs, err)
					}
					luaArgs = append(luaArgs, converted)
				}
				continue
			}
			converted, err := r.convertValue(arg, make(map[objectVisit]bool), 0)
			if err != nil {
				callbackErrors.set(err)
				return callbackErrorResults(callbackType, outputs, err)
			}
			luaArgs = append(luaArgs, converted)
		}

		luaResults, err := luaFunction.Call(luaArgs...)
		if err != nil {
			callbackErrors.set(err)
			return callbackErrorResults(callbackType, outputs, err)
		}
		defer func() {
			for _, result := range luaResults {
				result.Release()
			}
		}()

		valueCount := callbackType.NumOut()
		hasError := valueCount > 0 && callbackType.Out(valueCount-1) == errorType
		if hasError {
			valueCount--
		}

		for i := 0; i < valueCount && i < len(luaResults); i++ {
			targetType := callbackType.Out(i)
			if targetType == valueType {
				retained, retainErr := luaResults[i].Retain()
				if retainErr != nil {
					callbackErrors.set(retainErr)
					return callbackErrorResults(callbackType, outputs, retainErr)
				}
				outputs[i] = reflect.ValueOf(retained)
				continue
			}
			if isNonEmptyInterface(targetType) {
				adapted, adaptErr := r.adaptInterface(targetType, luaResults[i])
				if adaptErr != nil {
					callbackErrors.set(adaptErr)
					return callbackErrorResults(callbackType, outputs, adaptErr)
				}
				outputs[i] = adapted
				continue
			}
			if targetType == anyType {
				converted, convertErr := luaResults[i].Any()
				if convertErr != nil {
					callbackErrors.set(convertErr)
					return callbackErrorResults(callbackType, outputs, convertErr)
				}
				outputs[i] = toInterfaceValue(converted)
				continue
			}
			target := reflect.New(targetType)
			if err := luaResults[i].Decode(target.Interface()); err != nil {
				callbackErrors.set(err)
				return callbackErrorResults(callbackType, outputs, err)
			}
			outputs[i] = target.Elem()
		}
		return outputs
	})
}

func callbackErrorResults(callbackType reflect.Type, outputs []reflect.Value, err error) []reflect.Value {
	if len(outputs) > 0 && callbackType.Out(len(outputs)-1) == errorType {
		var errorResult error = err
		outputs[len(outputs)-1] = reflect.ValueOf(&errorResult).Elem()
	}
	return outputs
}

func errorResults(outputs []reflect.Type, err error) []reflect.Value {
	results := make([]reflect.Value, len(outputs))
	for i := 0; i < len(results)-1; i++ {
		results[i] = reflect.Zero(outputs[i])
	}
	var errorResult error = err
	results[len(results)-1] = reflect.ValueOf(&errorResult).Elem()
	return results
}

func toInterfaceValue(value any) reflect.Value {
	if value == nil {
		return reflect.Zero(anyType)
	}
	return reflect.ValueOf(value)
}

func lowerCamel(name string) string {
	runes := []rune(name)
	upperCount := 0
	for upperCount < len(runes) && unicode.IsUpper(runes[upperCount]) {
		upperCount++
	}
	if upperCount == 0 {
		return name
	}
	if upperCount == len(runes) {
		return strings.ToLower(name)
	}
	lowerCount := upperCount
	if upperCount > 1 {
		lowerCount--
	}
	return strings.ToLower(string(runes[:lowerCount])) + string(runes[lowerCount:])
}

func upperFirst(name string) string {
	runes := []rune(name)
	if len(runes) == 0 {
		return name
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
