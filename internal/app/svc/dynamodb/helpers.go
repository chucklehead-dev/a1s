package dynamodb

// helpers.go — pure helper functions for the DynamoDB cluster.
// Split from component.go to keep file length within the 500-line revive limit.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

func buildItemRow(schema TableSchema, attrs map[string]dbtypes.AttributeValue) ItemRow {
	pkVal := ""
	if av, ok := attrs[schema.PK]; ok {
		pkVal = awsclient.AttributeValueToString(av)
	}
	skVal := ""
	if schema.SK != "" {
		if av, ok := attrs[schema.SK]; ok {
			skVal = awsclient.AttributeValueToString(av)
		}
	}
	attrJSON := attrsToJSONString(attrs)
	return ItemRow{
		PKValue:  pkVal,
		SKValue:  skVal,
		Attrs:    attrs,
		AttrJSON: attrJSON,
	}
}

func attrsToJSONString(attrs map[string]dbtypes.AttributeValue) string {
	m := make(map[string]any, len(attrs))
	for k, v := range attrs {
		m[k] = attrValueToAny(v)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return string(b)
}

func attrValueToAny(av dbtypes.AttributeValue) any {
	switch v := av.(type) {
	case *dbtypes.AttributeValueMemberS:
		return v.Value
	case *dbtypes.AttributeValueMemberN:
		return json.Number(v.Value)
	case *dbtypes.AttributeValueMemberBOOL:
		return v.Value
	case *dbtypes.AttributeValueMemberNULL:
		return nil
	case *dbtypes.AttributeValueMemberB:
		return v.Value
	case *dbtypes.AttributeValueMemberSS:
		return v.Value
	case *dbtypes.AttributeValueMemberNS:
		return v.Value
	case *dbtypes.AttributeValueMemberBS:
		return v.Value
	case *dbtypes.AttributeValueMemberL:
		out := make([]any, len(v.Value))
		for i, elem := range v.Value {
			out[i] = attrValueToAny(elem)
		}
		return out
	case *dbtypes.AttributeValueMemberM:
		out := make(map[string]any, len(v.Value))
		for k, elem := range v.Value {
			out[k] = attrValueToAny(elem)
		}
		return out
	}
	return nil
}

func attrsToJSON(attrs map[string]dbtypes.AttributeValue) ([]byte, error) {
	m := make(map[string]any, len(attrs))
	for k, v := range attrs {
		m[k] = attrValueToAny(v)
	}
	return json.MarshalIndent(m, "", "  ")
}

func jsonToAttrs(jsonStr string) (map[string]dbtypes.AttributeValue, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(jsonStr), &m); err != nil {
		return nil, err
	}
	attrs := make(map[string]dbtypes.AttributeValue, len(m))
	for k, v := range m {
		attrs[k] = anyToAttrValue(v)
	}
	return attrs, nil
}

func anyToAttrValue(v any) dbtypes.AttributeValue {
	if v == nil {
		return &dbtypes.AttributeValueMemberNULL{Value: true}
	}
	switch val := v.(type) {
	case string:
		return &dbtypes.AttributeValueMemberS{Value: val}
	case float64:
		return &dbtypes.AttributeValueMemberN{Value: fmt.Sprintf("%g", val)}
	case json.Number:
		return &dbtypes.AttributeValueMemberN{Value: val.String()}
	case bool:
		return &dbtypes.AttributeValueMemberBOOL{Value: val}
	case map[string]any:
		attrs := make(map[string]dbtypes.AttributeValue, len(val))
		for k, elem := range val {
			attrs[k] = anyToAttrValue(elem)
		}
		return &dbtypes.AttributeValueMemberM{Value: attrs}
	case []any:
		elems := make([]dbtypes.AttributeValue, len(val))
		for i, elem := range val {
			elems[i] = anyToAttrValue(elem)
		}
		return &dbtypes.AttributeValueMemberL{Value: elems}
	}
	return &dbtypes.AttributeValueMemberS{Value: fmt.Sprintf("%v", v)}
}

func stringOrNumberAttrVal(attrType, value string) dbtypes.AttributeValue {
	if attrType == "N" {
		return &dbtypes.AttributeValueMemberN{Value: value}
	}
	return &dbtypes.AttributeValueMemberS{Value: value}
}

func buildSKCondition(
	skName, skType, op, val1, val2 string,
) (string, map[string]string, map[string]dbtypes.AttributeValue) {
	names := map[string]string{"#sk": skName}
	vals := map[string]dbtypes.AttributeValue{}
	switch op {
	case "=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk = :skv", names, vals
	case "begins_with":
		vals[":skv"] = &dbtypes.AttributeValueMemberS{Value: val1}
		return "begins_with(#sk, :skv)", names, vals
	case "between":
		vals[":skv1"] = stringOrNumberAttrVal(skType, val1)
		vals[":skv2"] = stringOrNumberAttrVal(skType, val2)
		return "#sk BETWEEN :skv1 AND :skv2", names, vals
	case "<":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk < :skv", names, vals
	case ">":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk > :skv", names, vals
	case "<=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk <= :skv", names, vals
	case ">=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk >= :skv", names, vals
	}
	return "", nil, nil
}

func buildCreateSkeleton(schema TableSchema) string {
	m := map[string]any{}
	switch schema.PKType {
	case "N":
		m[schema.PK] = 0
	default:
		m[schema.PK] = ""
	}
	if schema.SK != "" {
		switch schema.SKType {
		case "N":
			m[schema.SK] = 0
		default:
			m[schema.SK] = ""
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return string(b)
}

// parseTableSchema extracts the key schema from a DescribeTable response.
func parseTableSchema(out *dynamodb.DescribeTableOutput) TableSchema {
	if out == nil || out.Table == nil {
		return TableSchema{}
	}
	tbl := out.Table
	schema := TableSchema{}

	// Build attribute type map.
	attrTypes := map[string]string{}
	for _, ad := range tbl.AttributeDefinitions {
		if ad.AttributeName != nil {
			attrTypes[*ad.AttributeName] = string(ad.AttributeType)
		}
	}

	// Base table key schema.
	for _, ks := range tbl.KeySchema {
		if ks.AttributeName == nil {
			continue
		}
		switch ks.KeyType {
		case dbtypes.KeyTypeHash:
			schema.PK = *ks.AttributeName
			schema.PKType = attrTypes[*ks.AttributeName]
		case dbtypes.KeyTypeRange:
			schema.SK = *ks.AttributeName
			schema.SKType = attrTypes[*ks.AttributeName]
		}
	}

	// GSIs.
	for _, gsi := range tbl.GlobalSecondaryIndexes {
		if gsi.IndexName == nil {
			continue
		}
		g := GSISchema{Name: *gsi.IndexName}
		for _, ks := range gsi.KeySchema {
			if ks.AttributeName == nil {
				continue
			}
			switch ks.KeyType {
			case dbtypes.KeyTypeHash:
				g.PK = *ks.AttributeName
				g.PKType = attrTypes[*ks.AttributeName]
			case dbtypes.KeyTypeRange:
				g.SK = *ks.AttributeName
				g.SKType = attrTypes[*ks.AttributeName]
			}
		}
		schema.GSIs = append(schema.GSIs, g)
	}
	return schema
}

// stripCommentLines removes lines starting with '#' (editor header comments).
func stripCommentLines(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
