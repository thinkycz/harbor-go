package accountinput

import (
	"go.laravel.com/hash"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/models"
)

var Required = rule.Required.Message("required")

func Email(field *string, extra ...validation.Rule) validation.FieldRules {
	rules := []validation.Rule{Required, rule.Email.Message("invalidEmail"), rule.Message(rule.Max(255), "emailLength")}
	return rule.Field(field, append(rules, extra...)...)
}

func NewPassword(field *string, extra ...validation.Rule) validation.FieldRules {
	rules := []validation.Rule{Required, rule.Message(rule.Min(8), "passwordLength"), hash.Password.Message("passwordMax")}
	return rule.Field(field, append(rules, extra...)...)
}

func Locale(field *string) validation.FieldRules {
	return rule.Field(field, Required, rule.In(models.SupportedLocales()...).Message("invalidLocale"))
}
