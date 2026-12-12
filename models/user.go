package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
)

const DefaultLocale = "cs"

func SupportedLocales() []string {
	return []string{"en", "cs", "sk"}
}

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	Locale          string     `json:"locale" db:",default"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

type Users struct {
	auth.ModelUsers[User]
}

func (u Users) FindForLogin(ctx context.Context, email string) (*User, error) {
	user, err := u.ModelUsers.FindForLogin(ctx, email)
	if user != nil || err != nil {
		return user, err
	}

	// Older rows can contain mixed-case email addresses.
	matches, err := model.Query[User]().WhereRaw("lower(email) = ?", email).Limit(2).Get(ctx)
	if err != nil || len(matches) != 1 {
		return nil, err
	}
	return &matches[0], nil
}

func (Users) MarkEmailAsVerified(ctx context.Context, user *User) error {
	users := model.Query[User]().Where("id", "=", user.ID).Where("email", "=", user.Email)
	updated, err := users.WhereNull("email_verified_at").
		Update(ctx, db.Values{"email_verified_at": date.Now(ctx)})
	if err != nil || updated != 0 {
		return err
	}

	// A repeated click is valid only while the same address still belongs to this user.
	current, err := users.First(ctx)
	match, err := auth.Found(&current, err)
	if err != nil {
		return err
	}
	if match == nil {
		return auth.ErrInvalidVerificationLink
	}
	return nil
}
