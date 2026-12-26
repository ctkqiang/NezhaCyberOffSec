package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Schema struct {
	Type       string
	Properties map[string]*Schema
	Required   []string
	Items      *Schema
	Enum       []string
	MinLength  int
	MaxLength  int
	MinItems   int
	MaxItems   int
}

type jsonObject struct {
	entries []jsonEntry
	values  map[string]any
}

type jsonEntry struct {
	key   string
	value any
}

type Validator struct {
	Root *Schema
}

func (v *Validator) Validate(input string) error {
	if strings.TrimSpace(input) == "" {
		return errors.New("LLM 输出为空")
	}
	parsed, err := parseStrictJSON(input)
	if err != nil {
		return err
	}
	if v.Root == nil {
		return errors.New("LLM 输出校验失败：缺少 schema 定义")
	}
	if err := validateValue(v.Root, parsed, "$"); err != nil {
		return fmt.Errorf("LLM 输出校验失败：%w", err)
	}
	return nil
}

func parseStrictJSON(input string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.UseNumber()
	value, err := parseValue(decoder, 0)
	if err != nil {
		return nil, err
	}
	token, err := decoder.Token()
	if err == nil {
		_ = token
		return nil, errors.New("JSON 校验失败：末尾存在多余内容")
	}
	if !errors.Is(err, io.EOF) {
		return nil, errors.New("JSON 校验失败：末尾存在非法尾随内容")
	}
	return value, nil
}

func parseValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 16 {
		return nil, errors.New("JSON 校验失败：嵌套层级过深")
	}
	token, err := decoder.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("JSON 校验失败：内容为空或意外结束")
		}
		return nil, fmt.Errorf("JSON 校验失败：格式错误：%v", err)
	}
	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			obj := &jsonObject{values: make(map[string]any)}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return nil, fmt.Errorf("JSON 校验失败：对象字段解析失败：%v", err)
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, errors.New("JSON 校验失败：对象字段名必须为字符串")
				}
				if _, exists := obj.values[key]; exists {
					return nil, fmt.Errorf("JSON 校验失败：字段 %s 重复", key)
				}
				child, err := parseValue(decoder, depth+1)
				if err != nil {
					return nil, err
				}
				obj.entries = append(obj.entries, jsonEntry{key: key, value: child})
				obj.values[key] = child
			}
			closing, err := decoder.Token()
			if err != nil {
				return nil, fmt.Errorf("JSON 校验失败：对象未正确结束：%v", err)
			}
			if closing != json.Delim('}') {
				return nil, errors.New("JSON 校验失败：对象未正确结束")
			}
			return obj, nil
		case '[':
			items := make([]any, 0)
			for decoder.More() {
				child, err := parseValue(decoder, depth+1)
				if err != nil {
					return nil, err
				}
				items = append(items, child)
			}
			closing, err := decoder.Token()
			if err != nil {
				return nil, fmt.Errorf("JSON 校验失败：数组未正确结束：%v", err)
			}
			if closing != json.Delim(']') {
				return nil, errors.New("JSON 校验失败：数组未正确结束")
			}
			return items, nil
		default:
			return nil, errors.New("JSON 校验失败：遇到意外的分隔符")
		}
	case string, bool, nil, json.Number:
		return value, nil
	default:
		return nil, errors.New("JSON 校验失败：未知值类型")
	}
}

func validateValue(schema *Schema, value any, path string) error {
	if schema == nil {
		return fmt.Errorf("%s：schema 缺失", path)
	}
	switch schema.Type {
	case "object":
		obj, ok := value.(*jsonObject)
		if !ok {
			return fmt.Errorf("%s：类型错误，应为 object", path)
		}
		for _, required := range schema.Required {
			if _, exists := obj.values[required]; !exists {
				return fmt.Errorf("%s：缺少必填字段 %s", path, required)
			}
		}
		for _, entry := range obj.entries {
			prop, exists := schema.Properties[entry.key]
			if !exists {
				return fmt.Errorf("%s.%s：未知字段", path, entry.key)
			}
			if err := validateValue(prop, entry.value, path+"."+entry.key); err != nil {
				return err
			}
		}
		return nil
	case "array":
		items, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s：类型错误，应为 array", path)
		}
		if schema.MinItems > 0 && len(items) < schema.MinItems {
			return fmt.Errorf("%s：数量不足，至少需要 %d 项", path, schema.MinItems)
		}
		if schema.MaxItems > 0 && len(items) > schema.MaxItems {
			return fmt.Errorf("%s：数量超出限制，最多允许 %d 项", path, schema.MaxItems)
		}
		if schema.Items != nil {
			for i, item := range items {
				if err := validateValue(schema.Items, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
		return nil
	case "string":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s：类型错误，应为 string", path)
		}
		length := utf8.RuneCountInString(str)
		if schema.MinLength > 0 && length < schema.MinLength {
			return fmt.Errorf("%s：长度不足，至少 %d 个字符", path, schema.MinLength)
		}
		if schema.MaxLength > 0 && length > schema.MaxLength {
			return fmt.Errorf("%s：长度超出限制，最多 %d 个字符", path, schema.MaxLength)
		}
		if len(schema.Enum) > 0 {
			valid := false
			for _, allowed := range schema.Enum {
				if str == allowed {
					valid = true
					break
				}
			}
			if !valid {
				return fmt.Errorf("%s：枚举值无效", path)
			}
		}
		return nil
	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return fmt.Errorf("%s：类型错误，应为 integer", path)
		}
		if _, err := strconv.ParseInt(number.String(), 10, 64); err != nil {
			return fmt.Errorf("%s：类型错误，应为 integer", path)
		}
		return nil
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s：类型错误，应为 boolean", path)
		}
		return nil
	default:
		return fmt.Errorf("%s：schema 类型不受支持", path)
	}
}
