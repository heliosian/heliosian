export const waitingQuery = `(from GROUP @e (where (in kind "event" "party" "activity") (not (in status "closed" "cancelled")) (or (>= start today) (>= end today)) (not (manages @e))
  (in id (select MESSAGE.group (= kind "invitation") (in id (select RECIPIENT.message (or (= person @viewer) (in person (household @viewer)))))))
  (not (exists MEMBER (= person @viewer) (= member "yes") (or (= group @e.rsvp_yes) (= group @e.rsvp_no) (= group @e.rsvp_maybe) (= group @e.hidden_for))))) (order start asc) (columns name start all_day when_href))`;
