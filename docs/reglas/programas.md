# Programas y asistencia

- `program_participants.enrolled_at` represents the participant's real start date in the program. New participants receive it automatically, but authorized users must be able to correct it explicitly; never infer or move it automatically from attendance rows.
- Individual attendance counts only held sessions in the calendar-date window `enrolled_at <= session.date < earliest(dropped_at, completed_at)`. Enrollment is inclusive; withdrawal and completion are the first excluded day. Preserve real out-of-window attendance as clearly labelled history and never include it in rates.
- A Contact may participate in many Programs, but enrollment dates, lifecycle status, attendance, observations, outcomes and rates belong to the specific `program_participant_id`. Never merge or present one unqualified attendance score across Programs.
- Operational Program rosters default to active participants. Retired and completed participation remains available as history, is excluded from current headcount and current health, and still contributes to historical session metrics only when the session date was inside its participation window.
- `Retirar` is a lifecycle transition, not a deletion. Never physically delete a Program participation that has attendance, observations, notes or other activity; an administrative enrollment annulment is only valid for a proven empty enrollment created by mistake.
- Session attendance rosters and writes must enforce calendar-date eligibility in both frontend and backend. A session on the enrollment date is included; a session on the withdrawal/completion date is excluded. Corrections never delete attendance, and pending attendance is never an absence.
- Programs are groups of classes. New event workflows belong exclusively to the full Eventos module; do not reintroduce `type=event` creation inside Programas or duplicate Evento capabilities there.

Verificar dos matrículas de una persona en ventanas de fechas distintas. Las reglas de la [ficha](contactos.md) y las de [Observaciones](observaciones.md) se aplican también a los accesos de asistencia.
