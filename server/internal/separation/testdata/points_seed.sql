-- Contest points rows for the byte-identical test. The test site already
-- has a contest, two students (asha, ben) and one problem; this file adds a
-- finals row, awards (one removed after an integrity review) and an owner
-- adjustment. All times are far in the future so retention never touches
-- them.
INSERT INTO contest_points_finals (contest_id, final_at) VALUES
  ((SELECT id FROM contests LIMIT 1), 4102444800000);

INSERT INTO contest_points_awards (contest_id, user_id, place, field, points, removed_at, removed_reason, updated_at) VALUES
  ((SELECT id FROM contests LIMIT 1), (SELECT id FROM users WHERE email = 'asha@college.edu'), 1, 2, 100, NULL, NULL, 4102444900000),
  ((SELECT id FROM contests LIMIT 1), (SELECT id FROM users WHERE email = 'ben@college.edu'), 2, 2, 10, 4102445000000, 'integrity', 4102444900000);

INSERT INTO contest_points_adjustments (user_id, delta, reason, by_user, at) VALUES
  ((SELECT id FROM users WHERE email = 'ben@college.edu'), 15, 'Appeal upheld', (SELECT id FROM users WHERE email = 'owner@college.edu'), 4102445100000);
