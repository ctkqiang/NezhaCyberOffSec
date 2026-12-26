package llm

import (
	"strings"
	"testing"
)

func strictSampleSchema() *Schema {
	return &Schema{
		Type:     "object",
		Required: []string{"action", "name", "count", "enabled", "tags"},
		Properties: map[string]*Schema{
			"action":  {Type: "string", Enum: []string{"http_baseline", "dns_baseline"}},
			"name":    {Type: "string", MinLength: 2, MaxLength: 4},
			"count":   {Type: "integer"},
			"enabled": {Type: "boolean"},
			"tags":    {Type: "array", MinItems: 1, MaxItems: 3, Items: &Schema{Type: "string", MinLength: 1}},
			"nested":  {Type: "object", Properties: map[string]*Schema{"inner": {Type: "string"}}},
		},
	}
}

const strictValidJSON = `{"nested":{"inner":"值"},"action":"http_baseline","name":"中文","count":-3,"enabled":false,"tags":["a","b","c"]}`

func TestValidatorTable(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		root        *Schema
		errContains string
	}{
		{name: "合法完整输出", input: strictValidJSON},
		{name: "中文字符按字符计数取下限", input: `{"action":"dns_baseline","name":"中文","count":0,"enabled":true,"tags":["甲"]}`},
		{name: "中文字符按字符计数取上限", input: `{"action":"http_baseline","name":"四个汉字","count":9223372036854775807,"enabled":true,"tags":["x"]}`},
		{name: "嵌套对象可选省略", input: `{"action":"http_baseline","name":"abcd","count":1,"enabled":true,"tags":["x"]}`},
		{name: "允许空嵌套对象", input: `{"action":"http_baseline","name":"ab","count":1,"enabled":true,"tags":["x"],"nested":{}}`},
		{name: "空输入", input: "   ", errContains: "LLM 输出为空"},
		{name: "非JSON文本", input: "这是普通文本", errContains: "JSON 校验失败：格式错误"},
		{name: "Markdown代码围栏", input: "```json\n" + strictValidJSON + "\n```", errContains: "JSON 校验失败"},
		{name: "截断对象", input: `{"action":"http_baseline","name":"中文"`, errContains: "JSON 校验失败"},
		{name: "顶层重复字段", input: `{"action":"http_baseline","action":"dns_baseline","name":"中文","count":1,"enabled":true,"tags":["x"]}`, errContains: "JSON 校验失败：字段 action 重复"},
		{name: "嵌套重复字段", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["x"],"nested":{"inner":"a","inner":"b"}}`, errContains: "字段 inner 重复"},
		{name: "尾随合法JSON", input: strictValidJSON + ` {"action":"http_baseline"}`, errContains: "末尾存在多余内容"},
		{name: "尾随合法字面量", input: strictValidJSON + " 123", errContains: "末尾存在多余内容"},
		{name: "尾随非法内容", input: strictValidJSON + " 多余", errContains: "末尾存在非法尾随内容"},
		{name: "未知顶层字段", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["x"],"script":"curl"}`, errContains: "$.script：未知字段"},
		{name: "未知嵌套字段", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["x"],"nested":{"bad":1}}`, errContains: "$.nested.bad：未知字段"},
		{name: "缺少必填字段", input: `{"action":"http_baseline","name":"中文","enabled":true,"tags":["x"]}`, errContains: "$：缺少必填字段 count"},
		{name: "根类型错误", input: `["http_baseline"]`, errContains: "$：类型错误，应为 object"},
		{name: "嵌套对象类型错误", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["x"],"nested":"string"}`, errContains: "$.nested：类型错误，应为 object"},
		{name: "整数字段收到字符串", input: `{"action":"http_baseline","name":"中文","count":"1","enabled":true,"tags":["x"]}`, errContains: "$.count：类型错误，应为 integer"},
		{name: "整数字段收到小数", input: `{"action":"http_baseline","name":"中文","count":1.5,"enabled":true,"tags":["x"]}`, errContains: "$.count：类型错误，应为 integer"},
		{name: "整数字段收到布尔值", input: `{"action":"http_baseline","name":"中文","count":true,"enabled":true,"tags":["x"]}`, errContains: "$.count：类型错误，应为 integer"},
		{name: "整数溢出", input: `{"action":"http_baseline","name":"中文","count":999999999999999999999999,"enabled":true,"tags":["x"]}`, errContains: "$.count：类型错误，应为 integer"},
		{name: "布尔字段收到字符串", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":"yes","tags":["x"]}`, errContains: "$.enabled：类型错误，应为 boolean"},
		{name: "数组字段收到对象", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":{"a":1}}`, errContains: "$.tags：类型错误，应为 array"},
		{name: "字符串字段收到数字", input: `{"action":1,"name":"中文","count":1,"enabled":true,"tags":["x"]}`, errContains: "$.action：类型错误，应为 string"},
		{name: "枚举值无效", input: `{"action":"shell_exec","name":"中文","count":1,"enabled":true,"tags":["x"]}`, errContains: "$.action：枚举值无效"},
		{name: "枚举大小写敏感", input: `{"action":"HTTP_BASELINE","name":"中文","count":1,"enabled":true,"tags":["x"]}`, errContains: "枚举值无效"},
		{name: "长度低于下限按字符计数", input: `{"action":"http_baseline","name":"中","count":1,"enabled":true,"tags":["x"]}`, errContains: "$.name：长度不足，至少 2 个字符"},
		{name: "长度超出上限按字符计数", input: `{"action":"http_baseline","name":"一二三四五","count":1,"enabled":true,"tags":["x"]}`, errContains: "$.name：长度超出限制，最多 4 个字符"},
		{name: "数组数量不足", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":[]}`, errContains: "$.tags：数量不足，至少需要 1 项"},
		{name: "数组数量超出限制", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["a","b","c","d"]}`, errContains: "$.tags：数量超出限制，最多允许 3 项"},
		{name: "数组元素类型错误", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["a",1]}`, errContains: "$.tags[1]：类型错误，应为 string"},
		{name: "数组元素长度不足", input: `{"action":"http_baseline","name":"中文","count":1,"enabled":true,"tags":["a",""]}`, errContains: "$.tags[1]：长度不足，至少 1 个字符"},
		{name: "嵌套层级过深", input: strings.Repeat("[", 18) + strings.Repeat("]", 18), errContains: "嵌套层级过深"},
	}

	validator := &Validator{Root: strictSampleSchema()}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := validator
			if tc.root != nil {
				target = &Validator{Root: tc.root}
			}
			err := target.Validate(tc.input)
			if tc.errContains == "" {
				if err != nil {
					t.Fatalf("期望校验通过，实际错误：%v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际校验通过", tc.errContains)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if tc.name != "空输入" && !strings.HasPrefix(err.Error(), "LLM 输出校验失败：") && !strings.HasPrefix(err.Error(), "JSON 校验失败：") {
				t.Fatalf("解析前错误缺少约定前缀：%q", err.Error())
			}
		})
	}
}

func TestValidatorRootAndSchemaErrors(t *testing.T) {
	cases := []struct {
		name        string
		root        *Schema
		input       string
		errContains string
	}{
		{name: "缺少根schema", root: nil, input: strictValidJSON, errContains: "LLM 输出校验失败：缺少 schema 定义"},
		{name: "缺少字段schema", root: &Schema{Type: "object", Required: []string{"x"}, Properties: map[string]*Schema{"x": nil}}, input: `{"x":"a"}`, errContains: "$.x：schema 缺失"},
		{name: "不支持的schema类型", root: &Schema{Type: "number"}, input: `1`, errContains: "$：schema 类型不受支持"},
		{name: "空类型schema", root: &Schema{}, input: `{}`, errContains: "$：schema 类型不受支持"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := (&Validator{Root: tc.root}).Validate(tc.input)
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望错误包含 %q，实际：%v", tc.errContains, err)
			}
		})
	}
}

func TestValidatorArrayWithoutItemsSchemaAllowsScalars(t *testing.T) {
	root := &Schema{Type: "object", Required: []string{"values"}, Properties: map[string]*Schema{
		"values": {Type: "array"},
	}}
	if err := (&Validator{Root: root}).Validate(`{"values":[1,"a",true,null]}`); err != nil {
		t.Fatalf("未声明 items 的数组应允许任意元素：%v", err)
	}
	if err := (&Validator{Root: root}).Validate(`{"values":"not-array"}`); err == nil || !strings.Contains(err.Error(), "应为 array") {
		t.Fatalf("非数组应被拒绝：%v", err)
	}
}

func TestValidatorObjectWithNoDeclaredPropertiesRejectsUnknown(t *testing.T) {
	root := &Schema{Type: "object"}
	if err := (&Validator{Root: root}).Validate(`{}`); err != nil {
		t.Fatalf("空对象应通过：%v", err)
	}
	if err := (&Validator{Root: root}).Validate(`{"a":1}`); err == nil || !strings.Contains(err.Error(), "$.a：未知字段") {
		t.Fatalf("未声明字段应被拒绝：%v", err)
	}
}

func TestParseStrictJSONValidScalarsAndEscapes(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		errContains string
	}{
		{name: "字符串", input: `"含转义 \" 与 \\ 文本"`},
		{name: "数字", input: `123`},
		{name: "布尔", input: `false`},
		{name: "空值", input: `null`},
		{name: "空对象", input: `{}`},
		{name: "空数组", input: `[]`},
		{name: "孤立结束符", input: `}`, errContains: "JSON 校验失败"},
		{name: "对象缺少冒号", input: `{"a" 1}`, errContains: "JSON 校验失败"},
		{name: "数组缺少逗号", input: `[1 2]`, errContains: "JSON 校验失败"},
		{name: "对象字段名非字符串", input: `{1:2}`, errContains: "JSON 校验失败"},
		{name: "空内容EOF", input: ``, errContains: "内容为空或意外结束"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseStrictJSON(tc.input)
			if tc.errContains == "" {
				if err != nil {
					t.Fatalf("期望解析成功，实际错误：%v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望错误包含 %q，实际：%v", tc.errContains, err)
			}
		})
	}
}
