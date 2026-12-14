package serverinput

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/services"
)

type Form struct {
	Fresh       bool   `json:"fresh"`
	Timezone    string `json:"timezone"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Username    string `json:"username"`
	Port        int    `json:"port"`
	Environment string `json:"environment"`
	KeyPath     string `json:"keyPath"`
}

func (f *Form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Host, rule.Required, rule.Max(253), rule.Regex(`^[a-zA-Z0-9_:][a-zA-Z0-9_.:-]*$`)),
		rule.Field(&f.Username, rule.Regex(`^([a-zA-Z_][a-zA-Z0-9_.-]{0,63})?$`)),
		rule.Field(&f.Port, rule.Between(0, 65535)),
		rule.Field(&f.Environment, rule.Required, rule.In("production", "development", "staging")),
		rule.Field(&f.KeyPath, rule.Max(1024)),
	)
}

func (f *Form) Connection() services.Connection {
	return services.Connection{Host: f.Host, Username: f.Username, Port: f.Port, KeyPath: f.KeyPath}
}
