// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/stu/stuname"

// FormattedTextClass is STUConfigVarFormatString {m_formatSpecifier format, m_strings args, m_subjectGender flag}, a text formatter (the footer
// buttons' Text). Stock evaluator: the format (+0x20) is evaluated twice, as an object and as
// a string; every argument of the list (+0x10/+0x18) is evaluated to a string, an unanswered one to the
// empty string; the flag (+0x28) is an int. A format that gives no string (unset, unanswered,
// or a kind refuses) answers the empty string; a string with no object is the text itself; an
// object goes to the formatter (object, args, flag) (an prologue, then the localisation
// engine). The result is always a string and always answered (PROVEN).
// The server keeps the format's own value when one is given: the formatter with its arguments and flag is not modelled,
// and kinds other than strings are not turned into text (DIFFERS, see verified.csv).
const FormattedTextClass = stuname.STUConfigVarFormatString

func formattedText(o Config, ctx Context) Value {
	if o[stuname.M_formatSpecifier] == nil {
		return ""
	}
	v := Evaluate(o[stuname.M_formatSpecifier], ctx)
	if v == nil {
		return ""
	}
	return v
}
