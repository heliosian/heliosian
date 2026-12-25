package db

import (
	"fmt"
	"slices"
	"strings"
)

func servingDefinitions() string {
	roles, leaving, names, own := []string{}, []string{}, []string{}, []string{}
	others := "(!= c id)"
	for _, s := range servingGroups {
		roles = append(roles, s.role)
		names = append(names, s.column)
		others += fmt.Sprintf(" (!= c.%s id)", s.column)
		if s.goesWith {
			leaving = append(leaving, s.role)
			own = append(own, fmt.Sprintf("(= @g.%s @c)", s.column))
		}
	}
	either := func(roles []string) string {
		roles = slices.Compact(roles)
		last := len(roles) - 1
		return strings.Join(roles[:last], ", ") + " or " + roles[last]
	}
	named := func(columns ...string) string {
		out := ""
		for _, c := range columns {
			out += fmt.Sprintf("\n                 (select GROUP.%[1]s @r (= %[1]s @g) (counted %[1]s))", c)
		}
		return out
	}
	byGroups := named(append(names, "visible_to", "members_visible_to", "guests_invited_by", "eligible")...)
	return fmt.Sprintf(`; @c is @g's own %[5]s group, which a delete of @g takes with it
(define (goes_with @c @g)
  (or %[6]s))

; the row's reference column c names a group other than the row itself, of which the row is not a %[1]s group
(define (counted c)
  (and %[2]s))

; @g exists only to serve one group: one row names it, as its %[1]s group, and nothing else names it
(define (implementation_only @g)
  (and (= (tally @g%[3]s)
          1)
       (= (tally @g%[3]s%[4]s
                 (select RULE.target (= target @g))
                 (select RULE.within (= within @g))
                 (select APP.admins (= admins @g))
                 (select APP.visible_to (= visible_to @g))
                 (select WIDGET.group (= group @g))
                 (select WIDGET.visible_to (= visible_to @g))
                 (select PERSON.vc_classroom (= vc_classroom @g))
                 (select PERSON.classroom_override (= classroom_override @g))
                 (select PERSON.vc_crew (= vc_crew @g))
                 (select PERSON.crew_override (= crew_override @g))
                 (select PERSON.vc_department (= vc_department @g))
                 (select PERSON.department_override (= department_override @g)))
          1)))

`, either(roles), others, byGroups, named("parent"), either(leaving), strings.Join(own, " "))
}
