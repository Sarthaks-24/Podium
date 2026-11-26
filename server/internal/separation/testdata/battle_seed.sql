-- Battle rows and battle jobs for the byte-identical test. The test site
-- already has a contest, two students (asha, ben) and one problem; this
-- file adds a battle between them and battle jobs that carry a handler.
-- Battle job times are far in the future so retention never touches them.
INSERT INTO jobs (kind, priority, state, payload, summary, handler, contest_id, created_by, created_at, finished_at) VALUES
  ('submit', 20, 'done', '{"battle":1}', '{"verdict":"accepted"}', 'battle_submit', NULL, (SELECT id FROM users WHERE email = 'asha@college.edu'), 4102444800000, 4102444801000),
  ('run', 10, 'done', '{"battle":1,"run":true}', '{"verdict":"ok"}', 'battle_run', NULL, (SELECT id FROM users WHERE email = 'ben@college.edu'), 4102444800000, 4102444801000),
  ('submit', 20, 'queued', '{"battle":1}', '', 'battle_submit', NULL, (SELECT id FROM users WHERE email = 'ben@college.edu'), 4102444802000, NULL);

INSERT INTO battle_rooms (id, code, host_id, state, topics, difficulty, problem_count, minutes, rated_choice, created_at, started_at, ends_at, ended_at, ended_by, finalised_at, rated, unrated_reason) VALUES
  (1, 'ABCD', (SELECT id FROM users WHERE email = 'asha@college.edu'), 'ended', '["arrays"]', 'mixed', 1, 30, 1, 4102444700000, 4102444710000, 4102446510000, 4102444900000, 'all_finished', 4102444900000, 1, NULL),
  (2, 'WXYZ', (SELECT id FROM users WHERE email = 'ben@college.edu'), 'waiting', '[]', 'easy', 2, 20, 0, 4102445000000, NULL, NULL, NULL, NULL, NULL, 0, 'host_chose');

INSERT INTO battle_players (room_id, user_id, joined_at, left_at, gave_up_at) VALUES
  (1, (SELECT id FROM users WHERE email = 'asha@college.edu'), 4102444700000, NULL, NULL),
  (1, (SELECT id FROM users WHERE email = 'ben@college.edu'), 4102444705000, NULL, 4102444800000),
  (2, (SELECT id FROM users WHERE email = 'ben@college.edu'), 4102445000000, NULL, NULL);

INSERT INTO battle_problems (room_id, position, problem_id, revision_id) VALUES
  (1, 1, (SELECT problem_id FROM contest_problems LIMIT 1), (SELECT revision_id FROM contest_problems LIMIT 1));

INSERT INTO battle_submissions (id, room_id, user_id, position, problem_id, revision_id, kind, language, source, created_at, judged_at, verdict, failing_test, solved, job_id) VALUES
  (1, 1, (SELECT id FROM users WHERE email = 'asha@college.edu'), 1, (SELECT problem_id FROM contest_problems LIMIT 1), (SELECT revision_id FROM contest_problems LIMIT 1), 'submit', 'cpp17', 'correct', 4102444800000, 4102444801000, 'accepted', NULL, 1, (SELECT id FROM jobs WHERE handler = 'battle_submit' AND state = 'done')),
  (2, 1, (SELECT id FROM users WHERE email = 'ben@college.edu'), 1, (SELECT problem_id FROM contest_problems LIMIT 1), (SELECT revision_id FROM contest_problems LIMIT 1), 'run', 'cpp17', 'int32', 4102444800000, 4102444801000, 'ok', NULL, 0, (SELECT id FROM jobs WHERE handler = 'battle_run')),
  (3, 1, (SELECT id FROM users WHERE email = 'ben@college.edu'), 1, (SELECT problem_id FROM contest_problems LIMIT 1), (SELECT revision_id FROM contest_problems LIMIT 1), 'submit', 'cpp17', 'first', 4102444802000, NULL, NULL, NULL, 0, (SELECT id FROM jobs WHERE handler = 'battle_submit' AND state = 'queued'));

INSERT INTO battle_drafts (room_id, user_id, position, language, source, updated_at) VALUES
  (1, (SELECT id FROM users WHERE email = 'ben@college.edu'), 1, 'cpp17', 'draft', 4102444790000);

INSERT INTO battle_names (user_id, name, name_key, updated_at) VALUES
  ((SELECT id FROM users WHERE email = 'asha@college.edu'), 'Ash', 'ash', 4102444000000),
  ((SELECT id FROM users WHERE email = 'ben@college.edu'), 'Benji', 'benji', 4102444000000);

INSERT INTO battle_ratings (user_id, rating, battles, streak, best_streak, updated_at) VALUES
  ((SELECT id FROM users WHERE email = 'asha@college.edu'), 1216, 1, 1, 1, 4102444900000),
  ((SELECT id FROM users WHERE email = 'ben@college.edu'), 1184, 1, 0, 0, 4102444900000);

INSERT INTO battle_rating_changes (room_id, user_id, "before", "after", place, opponents, weight_note) VALUES
  (1, (SELECT id FROM users WHERE email = 'asha@college.edu'), 1200, 1216, 1, '[2]', ''),
  (1, (SELECT id FROM users WHERE email = 'ben@college.edu'), 1200, 1184, 2, '[1]', '');

INSERT INTO battle_rating_adjustments (user_id, "before", "after", reason, by_user, at) VALUES
  ((SELECT id FROM users WHERE email = 'ben@college.edu'), 1184, 1190, 'Adjusted by staff', (SELECT id FROM users WHERE email = 'owner@college.edu'), 4102445100000);

INSERT INTO battle_blocks (user_id, reason, by_user, at) VALUES
  ((SELECT id FROM users WHERE email = 'ben@college.edu'), 'test', (SELECT id FROM users WHERE email = 'owner@college.edu'), 4102445100000);
