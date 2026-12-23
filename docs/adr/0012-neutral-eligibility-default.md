# Neutral eligibility default

A fresh install ships with an empty required-tag list, so the Processing Gate does not block any Target until the operator configures a criterion. The previous shipped default (`[ArcA310]`) was one deployment's marker and silently excluded every other library.

We accept one extra setup step in exchange for out-of-the-box behaviour that is neutral and does not encode a third party's tag. Existing installations with a stored tag list are untouched. `enforce_tag_filter` is stored (default `true`) but is no longer read: enforcement is unconditional, and with no criterion there is no gate.

Status: accepted
