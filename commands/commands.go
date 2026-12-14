package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&AdminAudit{},
	&GoRelease{},
	&AdminTask{},
	&Continuity{},
	&RetirementHistory{}, &Monitor{}, &Control{},
}
