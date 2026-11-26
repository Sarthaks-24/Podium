// Battles setup screens (v2.2.0, stage J2). One in-memory server
// (tests/mocks/battles.ts) serves fifteen simulated students: a test gives a
// page to the students it drives and lets the server act for the others, as
// the real routes would. The screens are swept at 375, 768, 1024 and 1440 px
// in light and dark (no sideways scroll, one h1, the title, axe); the flows
// cover create, join by code and by link, the cap, leave, the host's
// settings, start, battles off, blocked, the rating area, the battle name
// and the hide-me setting, and the keyboard-only path through create and join.
import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { AXE_TAGS } from "./axe";
import { tabTo } from "./keyboard";
import { BattlesServer, install, type Options } from "./mocks/battles";
import { THEMES, WIDTHS } from "./audit/paths";

const SETTINGS = {
  topics: ["arrays", "math"],
  difficulty: "medium",
  problems: 2,
  minutes: 30,
  rated: true,
};

/** A room hosted by student 1 (Fast Fox) with the given other students already in it. */
function seeded(options: Options = {}, joiners: number[] = [2, 3]) {
  const server = new BattlesServer(options);
  const made = server.create(1, SETTINGS);
  expect(made.status).toBe(201);
  for (const id of joiners) expect(server.join(id, "K7Q2").status).toBe(200);
  return server;
}

async function as(
  page: Page,
  server: BattlesServer,
  user: number,
  path: string,
) {
  await install(page, server, user);
  await page.goto(path);
}

async function settle(page: Page) {
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(
    () => new Promise((resolve) => requestAnimationFrame(() => resolve(null))),
  );
}

interface Screen {
  name: string;
  title: string;
  user: number;
  path: string;
  server: () => BattlesServer;
  ready: (page: Page) => Promise<unknown>;
}

const SCREENS: Screen[] = [
  {
    name: "battles",
    title: "Battles",
    user: 2,
    path: "/battles",
    server: () => new BattlesServer({ rating: true }),
    ready: async (p) => {
      await expect(p.getByText("Your rating")).toBeVisible();
      await expect(p.getByText(/^Adjusted by staff: \+25,/)).toBeVisible();
    },
  },
  {
    name: "battles-no-rating",
    title: "Battles",
    user: 2,
    path: "/battles",
    server: () => new BattlesServer(),
    ready: (p) =>
      expect(p.getByRole("textbox", { name: "Battle name" })).toBeVisible(),
  },
  {
    name: "battles-off",
    title: "Battles",
    user: 2,
    path: "/battles",
    server: () => new BattlesServer({ on: false }),
    ready: (p) =>
      expect(p.getByText("Battles are off right now")).toBeVisible(),
  },
  {
    name: "new-battle",
    title: "New battle",
    user: 2,
    path: "/battles/new",
    server: () => new BattlesServer(),
    ready: (p) =>
      expect(p.getByRole("button", { name: "Create room" })).toBeVisible(),
  },
  {
    name: "waiting-host",
    title: "Waiting room",
    user: 1,
    path: "/battles/room/K7Q2",
    server: () => seeded(),
    ready: (p) =>
      expect(p.getByRole("button", { name: "Start battle" })).toBeVisible(),
  },
  {
    name: "waiting-player",
    title: "Waiting room",
    user: 2,
    path: "/battles/room/K7Q2",
    server: () => seeded(),
    ready: (p) =>
      expect(p.getByRole("button", { name: "Leave room" })).toBeVisible(),
  },
  {
    name: "waiting-full",
    title: "Waiting room",
    user: 16,
    path: "/battles/room/K7Q2",
    server: () => seeded({}, [2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]),
    ready: (p) => expect(p.getByText("The room is full.")).toBeVisible(),
  },
  {
    name: "join-full",
    title: "Join a battle",
    user: 16,
    path: "/battles/join/K7Q2",
    server: () => seeded({ playersMax: 3 }),
    ready: (p) =>
      expect(p.getByRole("alert")).toContainText("This room is full"),
  },
  {
    name: "join-blocked",
    title: "Join a battle",
    user: 5,
    path: "/battles/join/K7Q2",
    server: () => seeded({ blocked: [5] }),
    ready: (p) =>
      expect(p.getByText("You can't play battles right now.")).toBeVisible(),
  },
];

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });

    for (const screen of SCREENS) {
      test(screen.name, async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await as(page, screen.server(), screen.user, screen.path);
        await screen.ready(page);
        for (const width of WIDTHS) {
          await page.setViewportSize({
            width,
            height: width < 768 ? 812 : 900,
          });
          await settle(page);
          const overflow = await page.evaluate(
            () =>
              document.documentElement.scrollWidth -
              document.documentElement.clientWidth,
          );
          expect(
            overflow,
            `horizontal overflow at ${width}px`,
          ).toBeLessThanOrEqual(0);
          await expect(page.locator("h1")).toHaveCount(1);
          await expect(page).toHaveTitle(`${screen.title} · podium`);
          const results = await new AxeBuilder({ page })
            .withTags(AXE_TAGS)
            .analyze();
          expect(
            results.violations.map(
              (v) =>
                `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`,
            ),
            `axe at ${width}px`,
          ).toEqual([]);
        }
      });
    }
  });
}

test.describe("battles setup flows", () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test("the Battles link shows while battles are on and not when they are off", async ({
    page,
  }) => {
    await as(page, new BattlesServer(), 2, "/me");
    await expect(
      page
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: "Battles" }),
    ).toBeVisible();
    const off = await page.context().newPage();
    await as(off, new BattlesServer({ on: false }), 2, "/me");
    await expect(
      off
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: "Contests" }),
    ).toBeVisible();
    await expect(
      off
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: "Battles" }),
    ).toHaveCount(0);
  });

  test("create a room: the form sends the chosen settings and lands in the waiting room", async ({
    page,
  }) => {
    const server = new BattlesServer();
    await as(page, server, 2, "/battles/new");
    await expect(
      page.getByText("Choose at least one topic.").first(),
    ).toBeVisible();
    await expect(page.getByLabel("Trees")).toBeDisabled();
    await page.getByLabel("Arrays").check();
    await expect(page.getByText("3 problems match.")).toBeVisible();
    await page.getByLabel("Math").check();
    await expect(page.getByText("Up to 7 problems may match.")).toBeVisible();
    await page.getByLabel("Medium").check();
    await page.getByLabel("Problems").fill("9");
    await page.getByLabel("Minutes").fill("25");
    await page.getByLabel("Unrated").check();
    await page.getByRole("button", { name: "Create room" }).click();
    await expect(page).toHaveURL(/\/battles\/room\/K7Q2$/);
    expect(server.log.at(-1)).toMatchObject({
      method: "POST",
      path: "/api/battles/rooms",
      body: {
        topics: ["arrays", "math"],
        difficulty: "medium",
        problems: 3,
        minutes: 25,
        rated: false,
      },
    });
    await expect(page.locator(".code")).toHaveText("K7Q2");
    await expect(
      page.getByText("Arrays, Math. Medium, 3 problems, 25 minutes, unrated."),
    ).toBeVisible();
  });

  test("the problem count is capped by what matches", async ({ page }) => {
    await as(page, new BattlesServer(), 2, "/battles/new");
    await page.getByLabel("Graphs").check();
    await page.getByLabel("Hard").check();
    await expect(page.getByText("2 problems match.")).toBeVisible();
    await page.getByLabel("Problems").fill("5");
    await expect(page.getByLabel("Problems")).toHaveValue("2");
    await expect(page.getByText("From 1 to 2.")).toBeVisible();
  });

  test("a minutes value outside 10 to 90 is refused in place", async ({
    page,
  }) => {
    const server = new BattlesServer();
    await as(page, server, 2, "/battles/new");
    await page.getByLabel("Arrays").check();
    await page.getByLabel("Minutes").fill("5");
    await page.getByRole("button", { name: "Create room" }).click();
    await expect(page.getByText("Choose from 10 to 90 minutes.")).toBeVisible();
    expect(server.log).toHaveLength(0);
  });

  test("a contest running refuses Create with the server sentence", async ({
    page,
  }) => {
    await as(
      page,
      new BattlesServer({ contestRunning: true }),
      2,
      "/battles/new",
    );
    await page.getByLabel("Arrays").check();
    await page.getByRole("button", { name: "Create room" }).click();
    await expect(page.getByRole("alert")).toHaveText(
      "Battles can't start while a contest is running. Try again after it ends.",
    );
    await expect(page).toHaveURL(/\/battles\/new$/);
  });

  test("a blocked student gets the blocked message on Create", async ({
    page,
  }) => {
    await as(page, new BattlesServer({ blocked: [2] }), 2, "/battles/new");
    await page.getByLabel("Arrays").check();
    await page.getByRole("button", { name: "Create room" }).click();
    await expect(
      page.getByText("You can't play battles right now. Ask an admin."),
    ).toBeVisible();
  });

  test("battles off: every screen says so", async ({ page }) => {
    const server = new BattlesServer({ on: false });
    await as(page, server, 2, "/battles");
    await expect(page.getByText("Battles are off right now")).toBeVisible();
    await page.goto("/battles/new");
    await expect(page.getByText("Battles are off right now")).toBeVisible();
    await page.goto("/battles/join/K7Q2");
    await expect(page.getByText("Battles are off right now")).toBeVisible();
    await page.goto("/battles/room/K7Q2");
    await expect(page.getByText("Battles are off right now")).toBeVisible();
  });

  test("join by code typed in lower case", async ({ page }) => {
    const server = seeded({}, []);
    await as(page, server, 2, "/battles");
    await page.getByLabel("Join with a room code").fill("k7q2");
    await expect(page.getByLabel("Join with a room code")).toHaveValue("K7Q2");
    await page.getByRole("button", { name: "Join room" }).click();
    await expect(page).toHaveURL(/\/battles\/room\/K7Q2$/);
    await expect(
      page.getByRole("list").filter({ hasText: "Fast Fox" }),
    ).toContainText("Player 2");
    await expect(page.getByText("2 of 15 players")).toBeVisible();
    expect(server.log.at(-1)).toMatchObject({
      user: 2,
      path: "/api/battles/rooms/K7Q2/join",
    });
  });

  test("a short code is refused before any request", async ({ page }) => {
    const server = seeded({}, []);
    await as(page, server, 2, "/battles");
    await page.getByLabel("Join with a room code").fill("ab");
    await page.getByRole("button", { name: "Join room" }).click();
    await expect(
      page.getByText("Enter the 4-character room code."),
    ).toBeVisible();
    expect(server.log).toHaveLength(0);
  });

  test("the invite link joins on open", async ({ page }) => {
    const server = seeded({}, []);
    await as(page, server, 3, "/battles/join/k7q2");
    await expect(page).toHaveURL(/\/battles\/room\/K7Q2$/);
    await expect(
      page.getByRole("button", { name: "Leave room" }),
    ).toBeVisible();
    expect(server.room("K7Q2")?.members.map((m) => m.user)).toEqual([1, 3]);
  });

  test("a code no room has says so", async ({ page }) => {
    await as(page, new BattlesServer(), 3, "/battles/join/ZZZZ");
    await expect(page.getByRole("alert")).toHaveText(
      "No room has that code. Check it with the host.",
    );
  });

  test("Copy code and Copy link", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await as(page, seeded(), 1, "/battles/room/K7Q2");
    await page.getByRole("button", { name: "Copy code" }).click();
    await expect(page.getByText("Copied the room code")).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      "K7Q2",
    );
    await page.getByRole("button", { name: "Copy link" }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      `${new URL(page.url()).origin}/battles/join/K7Q2`,
    );
  });

  test("fifteen students fill a room; the sixteenth is turned away; one leaves", async ({
    page,
    browser,
  }) => {
    const server = seeded({}, []);
    await as(page, server, 1, "/battles/room/K7Q2");
    await expect(page.getByText("1 of 15 players")).toBeVisible();
    for (let id = 2; id <= 15; id++)
      expect(server.join(id, "K7Q2").status).toBe(200);
    await expect(page.getByText("15 of 15 players")).toBeVisible({
      timeout: 10_000,
    });
    await expect(page.getByText("The room is full.")).toBeVisible();
    await expect(
      page.getByRole("listitem").filter({ hasText: "Player 15" }),
    ).toBeVisible();

    const late = await (await browser.newContext()).newPage();
    await as(late, server, 16, "/battles/join/K7Q2");
    await expect(late.getByRole("alert")).toContainText("This room is full");
    await late.context().close();

    server.leave(15, "K7Q2");
    await expect(page.getByText("14 of 15 players")).toBeVisible({
      timeout: 10_000,
    });
    await expect(
      page.getByRole("listitem").filter({ hasText: "Player 15" }),
    ).toHaveCount(0);
  });

  test("a lower player cap from the server shows in the count", async ({
    page,
  }) => {
    await as(page, seeded({ playersMax: 4 }, [2, 3]), 2, "/battles/room/K7Q2");
    await expect(page.getByText("3 of 4 players")).toBeVisible();
  });

  test("leave goes back to Battles and the room loses the player", async ({
    page,
  }) => {
    const server = seeded();
    await as(page, server, 2, "/battles/room/K7Q2");
    await page.getByRole("button", { name: "Leave room" }).click();
    await expect(page).toHaveURL(/\/battles$/);
    expect(server.room("K7Q2")?.members.find((m) => m.user === 2)?.left).toBe(
      true,
    );
  });

  test("only the host sees Start battle and Change settings", async ({
    page,
  }) => {
    await as(page, seeded(), 2, "/battles/room/K7Q2");
    await expect(
      page.getByRole("button", { name: "Leave room" }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Start battle" }),
    ).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Change settings" }),
    ).toHaveCount(0);
    await expect(
      page.getByText("Only the host can start the battle."),
    ).toBeVisible();
  });

  test("the host changes the settings while waiting, and others see them", async ({
    page,
    browser,
  }) => {
    const server = seeded();
    await as(page, server, 1, "/battles/room/K7Q2");
    const other = await (await browser.newContext()).newPage();
    await as(other, server, 2, "/battles/room/K7Q2");
    await expect(
      other.getByText("Arrays, Math. Medium, 2 problems, 30 minutes, rated."),
    ).toBeVisible();

    await page.getByRole("button", { name: "Change settings" }).click();
    await page.getByLabel("Minutes").fill("45");
    await page.getByLabel("Easy").check();
    await page.getByLabel("Unrated").check();
    await page.getByRole("button", { name: "Save settings" }).click();
    await expect(
      page.getByText("Arrays, Math. Easy, 2 problems, 45 minutes, unrated."),
    ).toBeVisible();
    expect(server.log.at(-1)).toMatchObject({
      method: "PUT",
      path: "/api/battles/rooms/K7Q2",
      body: { difficulty: "easy", minutes: 45, rated: false },
    });
    await expect(
      other.getByText("Arrays, Math. Easy, 2 problems, 45 minutes, unrated."),
    ).toBeVisible({ timeout: 10_000 });
    await other.context().close();
  });

  test("Start battle hands everyone over to the battle route", async ({
    page,
    browser,
  }) => {
    const server = seeded();
    await as(page, server, 1, "/battles/room/K7Q2");
    const other = await (await browser.newContext()).newPage();
    await as(other, server, 2, "/battles/room/K7Q2");
    await expect(
      other.getByRole("button", { name: "Leave room" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Start battle" }).click();
    await expect(page).toHaveURL(/\/battles\/play\/K7Q2$/);
    await expect(other).toHaveURL(/\/battles\/play\/K7Q2$/, {
      timeout: 10_000,
    });
    await other.context().close();
  });

  test("a room that has started refuses a new joiner in place", async ({
    page,
  }) => {
    const server = seeded();
    server.start(1, "K7Q2");
    await as(page, server, 4, "/battles/join/K7Q2");
    await expect(page.getByRole("alert")).toHaveText(
      "This battle has already started.",
    );
  });

  test("the rating and the leaderboard show when the server has them", async ({
    page,
  }) => {
    await as(page, new BattlesServer({ rating: true }), 3, "/battles");
    await expect(page.getByText("1,284").first()).toBeVisible();
    await expect(page.getByText("+18 last battle")).toBeVisible();
    await expect(page.getByText("Win streak 3. 21 battles.")).toBeVisible();
    const table = page.getByRole("table");
    await expect(table.getByRole("row")).toHaveCount(4);
    await expect(table.getByRole("row", { name: /Player 3/ })).toContainText(
      "1,284",
    );
  });

  test("without the rating routes the area is hidden and the rest works", async ({
    page,
  }) => {
    await as(page, new BattlesServer(), 3, "/battles");
    await expect(page.getByRole("link", { name: "Create room" })).toBeVisible();
    await expect(page.getByText("Your rating")).toHaveCount(0);
    await expect(
      page.getByRole("heading", { name: "Leaderboard" }),
    ).toHaveCount(0);
  });

  test("the battle name saves, and a taken name is refused in place", async ({
    page,
  }) => {
    const server = new BattlesServer();
    await as(page, server, 2, "/battles");
    await expect(
      page.getByRole("textbox", { name: "Battle name" }),
    ).toHaveValue("Player 2");
    await page.getByRole("textbox", { name: "Battle name" }).fill("Quick Fox");
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(page.getByText("Battle name saved")).toBeVisible();
    expect(server.log.at(-1)).toMatchObject({
      method: "PUT",
      path: "/api/battles/me/name",
      body: { name: "Quick Fox" },
    });
    await page.getByRole("textbox", { name: "Battle name" }).fill("player 3");
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(
      page
        .getByRole("alert")
        .filter({ hasText: "That name is taken. Try another." }),
    ).toBeVisible();
    await page.getByRole("textbox", { name: "Battle name" }).fill("x");
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(
      page.getByRole("alert").filter({ hasText: "Use 3 to 20 letters" }),
    ).toBeVisible();
  });

  test("hide me from leaderboards is a profile setting that is saved", async ({
    page,
  }) => {
    const server = new BattlesServer();
    await as(page, server, 2, "/me");
    const box = page.getByLabel("Hide me from leaderboards");
    await expect(box).not.toBeChecked();
    await box.check();
    await expect(
      page.getByText("You are hidden from leaderboards"),
    ).toBeVisible();
    expect(server.log.at(-1)).toMatchObject({
      method: "PUT",
      path: "/api/me/leaderboards",
      body: { hidden: true },
    });
    await box.uncheck();
    expect(server.log.at(-1)).toMatchObject({ body: { hidden: false } });
  });

  test("the setting starts ticked for a student who hid themselves", async ({
    page,
  }) => {
    await as(page, new BattlesServer({ hidden: [2] }), 2, "/me");
    await expect(page.getByLabel("Hide me from leaderboards")).toBeChecked();
  });

  test("the waiting room takes a pushed battle_room event without reading the room again", async ({
    page,
  }) => {
    const server = seeded();
    const reads: string[] = [];
    page.on("request", (req) => {
      if (
        req.method() === "GET" &&
        new URL(req.url()).pathname === "/api/battles/rooms/K7Q2"
      )
        reads.push(req.url());
    });
    await as(page, server, 1, "/battles/room/K7Q2");
    const list = page.getByRole("list").filter({ hasText: "Fast Fox" });
    await expect(list).toContainText("Player 2");
    await expect(list).not.toContainText("Player 4");
    expect(server.join(4, "K7Q2").status).toBe(200); // the mock server pushes the event, as the real one does
    // The old poll came every 3 s; the event arrives with the next stream read.
    await expect(list).toContainText("Player 4", { timeout: 2000 });
    expect(reads).toHaveLength(1);
  });

  test("keyboard only: create a room, then join one", async ({
    page,
    browser,
  }) => {
    const server = new BattlesServer();
    await as(page, server, 1, "/battles");
    await expect(
      page.getByRole("textbox", { name: "Battle name" }),
    ).toBeVisible();
    await tabTo(page, page.getByRole("link", { name: "Create room" }));
    await page.keyboard.press("Enter");
    await expect(
      page.getByRole("button", { name: "Create room" }),
    ).toBeVisible();
    await tabTo(page, page.getByLabel("Arrays"));
    await page.keyboard.press("Space");
    await tabTo(page, page.getByLabel("Minutes"));
    await page.keyboard.press("Control+A");
    await page.keyboard.type("20");
    await tabTo(page, page.getByRole("button", { name: "Create room" }));
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/battles\/room\/K7Q2$/);
    expect(server.log.at(-1)).toMatchObject({
      body: { topics: ["arrays"], minutes: 20 },
    });

    const joiner = await (await browser.newContext()).newPage();
    await as(joiner, server, 2, "/battles");
    await expect(
      joiner.getByRole("textbox", { name: "Battle name" }),
    ).toBeVisible();
    await tabTo(joiner, joiner.getByLabel("Join with a room code"));
    await joiner.keyboard.type("k7q2");
    await joiner.keyboard.press("Enter");
    await expect(joiner).toHaveURL(/\/battles\/room\/K7Q2$/);
    await tabTo(joiner, joiner.getByRole("button", { name: "Leave room" }));
    await joiner.keyboard.press("Enter");
    await expect(joiner).toHaveURL(/\/battles$/);
    await joiner.context().close();
  });
});
