const { chromium } = require("playwright-core");
const fs = require("node:fs"),
  child = require("node:child_process"),
  path = require("node:path"),
  os = require("node:os");
const { randomUUID } = require("node:crypto");
const { once } = require("node:events");
const { createServer } = require("node:net");
const { setTimeout: delay } = require("node:timers/promises");

const host = "127.0.0.1";

async function freePort() {
  const socket = createServer();
  const listening = once(socket, "listening");
  socket.listen(0, host);
  await listening;
  const { port } = socket.address();
  await new Promise((resolve, reject) => socket.close(error => error ? reject(error) : resolve()));
  return port;
}

async function waitForFixture(url, instance, processError) {
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    const startError = processError();
    if (startError) throw startError;
    const response = await fetch(url + "/api/health", {
      redirect: "error",
      signal: AbortSignal.timeout(500),
    }).catch(() => null);
    if (response) {
      if (!response.ok) throw Error("Browser fixture health returned HTTP " + response.status);
      const health = await response.json();
      if (health.product !== "openagentinbox" || health.instance !== instance || health.setup !== true || typeof health.version !== "string" || !health.version) {
        throw Error("Browser fixture listener identity or fresh setup state did not match");
      }
      const exitError = processError();
      if (exitError) throw exitError;
      return health.version;
    }
    await delay(100);
  }
  throw Error("Timed out waiting for the browser fixture daemon");
}

(async () => {
  const daemon = process.argv[2];
  if (!daemon || !path.isAbsolute(daemon)) throw Error("Supply the absolute path of the built fixture daemon");
  const arch = process.arch === "x64" ? "amd64" : process.arch;
  const native = path.resolve(__dirname, "../../dist/ui/clients", process.platform + "-" + arch);
  fs.accessSync(daemon, fs.constants.X_OK);
  fs.accessSync(native, fs.constants.X_OK);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "oai-browser-"));
  const fixtureEnv = { HOME: dir, TMPDIR: dir, PATH: "/usr/bin:/bin" };
  let proc, closed, spawnError, browser, context;
  try {
    const port = await freePort();
    const url = "http://" + host + ":" + port;
    // The reservation is released before spawning. A fresh instance ID rejects a
    // different listener if another process acquires the port in that interval.
    const instance = randomUUID();
    proc = child.spawn(daemon, ["serve"], {
      env: {
        ...fixtureEnv,
        INBOX_LISTEN: host,
        INBOX_ORIGIN: url,
        INBOX_PORT: String(port),
        INBOX_UI: path.resolve(__dirname, "../out"),
        INBOX_DATA: dir,
        INBOX_DEPLOY_INSTANCE: instance,
      },
      stdio: ["ignore", "inherit", "inherit"],
    });
    closed = new Promise(resolve => proc.once("close", resolve));
    proc.once("error", error => { spawnError = error; });
    const fixtureVersion=await waitForFixture(url, instance, () => {
      if (spawnError) return spawnError;
      if (proc.exitCode !== null || proc.signalCode !== null) {
        return Error("Browser fixture daemon exited: " + (proc.exitCode ?? proc.signalCode));
      }
    });
    const chromePath = process.env.CHROME_PATH || "/Applications/Google Chrome.app";
    const executablePath = chromePath?.endsWith(".app")
      ? path.join(chromePath, "Contents", "MacOS", "Google Chrome")
      : chromePath;
    browser = await chromium.launch({
      executablePath,
      env: fixtureEnv,
      ...(process.platform === "linux" ? {
        args: ["--no-sandbox", "--disable-dev-shm-usage", "--no-zygote", "--single-process"],
      } : {}),
    });
    context = await browser.newContext({
      viewport: { width: 1200, height: 800 },
    });
    const page = await context.newPage();
    page.setDefaultTimeout(10000);
    page.on("pageerror", console.error);
    await page.goto(url);
    await page
      .getByLabel("Setup code")
      .fill(fs.readFileSync(path.join(dir, "setup-code"), "utf8"));
    await page.getByLabel("Username").fill("Rod");
    await page
      .getByLabel("Password", { exact: false })
      .fill("disposable-test-only");
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByRole("button", { name: "Add your first agent" }).waitFor();
    // Discovery can fail independently of the running server; a retry shows
    // the newly fetched tag without requiring the real GitHub service.
    let releaseChecks=0;
    await page.route("**/api/desk/release", route => {
      releaseChecks++;
      return releaseChecks===1 ? route.fulfill({status:503,json:{error:"Release check unavailable"}})
        : route.fulfill({json:{latest:"v1.2.3"}});
    });
    await page.getByRole("button",{name:"Settings",exact:true}).click();
    const installation=page.locator(".installation");
    const installedRow=installation.locator("div").filter({has:page.getByText("Installed server version",{exact:true})});
    const releaseRow=installation.locator("div").filter({has:page.getByText("Latest published release",{exact:true})});
    await releaseRow.getByText("Unavailable",{exact:true}).waitFor();
    await installedRow.getByText(fixtureVersion,{exact:true}).waitFor();
    await installation.getByRole("button",{name:"Check again"}).click();
    await releaseRow.getByText("v1.2.3",{exact:true}).waitFor();
    if(releaseChecks!==2)throw Error("Release retry did not make exactly one new check");
    // Exercise the owner action with a fake helper response; no real upgrade is run.
    let upgradeCalls=0;
    await page.route("**/api/desk/upgrade", route => {
      upgradeCalls++;
      if(route.request().method()!=="POST" || route.request().postDataJSON().version!=="v1.2.3")throw Error("Incorrect upgrade request");
      return route.fulfill({status:503,json:{error:"Upgrade service unavailable"}});
    });
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).click();
    if(upgradeCalls!==0)throw Error("Opening confirmation sent an upgrade request");
    await installation.getByRole("button",{name:"Cancel"}).click();
    if(upgradeCalls!==0)throw Error("Cancelling confirmation sent an upgrade request");
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).click();
    await installation.getByRole("button",{name:"Confirm upgrade"}).click();
    await installation.getByRole("alert").getByText("The upgrade outcome is unknown. Check the installation before trying again.").waitFor();
    if(await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).count())throw Error("Ambiguous HTTP response allowed another request");
    if(upgradeCalls!==1)throw Error("Upgrade did not issue exactly one request");
    await page.unroute("**/api/desk/upgrade");
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    await page.getByRole("button",{name:"Settings",exact:true}).click();
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).waitFor();
    await page.route("**/api/desk/upgrade", route => route.fulfill({json:{state:"accepted"}}));
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).click();
    await installation.getByRole("button",{name:"Confirm upgrade"}).click();
    await installation.getByRole("alert").getByText("The upgrade outcome is unknown. Check the installation before trying again.").waitFor();
    if(await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).count())throw Error("Malformed success allowed another request");
    await page.unroute("**/api/desk/upgrade");
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    await page.getByRole("button",{name:"Settings",exact:true}).click();
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).waitFor();
    await page.route("**/api/desk/upgrade", route => route.abort());
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).click();
    await installation.getByRole("button",{name:"Confirm upgrade"}).click();
    await installation.getByRole("alert").getByText("The upgrade outcome is unknown. Check the installation before trying again.").waitFor();
    if(await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).count())throw Error("Disconnected request allowed another request");
    await page.unroute("**/api/desk/upgrade");
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    await page.getByRole("button",{name:"Settings",exact:true}).click();
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).waitFor();
    await page.route("**/api/desk/upgrade", route => route.fulfill({json:{state:"accepted",attempt:"fixture-attempt"}}));
    await installation.getByRole("button",{name:"Upgrade to v1.2.3"}).click();
    await installation.getByRole("button",{name:"Confirm upgrade"}).click();
    await installation.getByRole("status").getByText("Upgrade accepted. The service may briefly disconnect.").waitFor();
    await page.unroute("**/api/desk/upgrade");
    await page.unroute("**/api/desk/release");
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    // Agents is three pages: the list, adding, and settings.
    const agentsTab=name=>page.getByRole("navigation",{name:"Agent pages"}).getByRole("link",{name}).click();
    await agentsTab(/^Add an agent/);
    await page.getByRole("button",{name:"Generate pairing token"}).click();
    const pairCode=await page.getByLabel("Pairing token",{exact:true}).inputValue();
    if(!(await page.getByLabel("Login command",{exact:true}).textContent()).startsWith("openagentinbox-client login http"))throw Error("The login command is not a complete copyable block");
    await page.locator(".copy-value").filter({has:page.getByLabel("Login command",{exact:true})}).getByRole("button",{name:"Copy",exact:true}).waitFor();
    const login=child.spawnSync(native,["login",url],{env:fixtureEnv,input:pairCode+"\n",encoding:"utf8"});
    if(login.status!==0 || JSON.parse(login.stdout).status!=="paired")throw Error("CLI login failed");
    await page.getByText("CLI paired.",{exact:true}).waitFor();
    // The only paired CLI is already chosen: adding a name is typing it and pressing one button.
    await page.getByLabel("Agent names",{exact:true}).fill("onboarding-demo");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    await page.getByText(/^Added onboarding-demo to /).waitFor();
    const onboard=child.spawnSync(native,["onboard",url],{env:fixtureEnv,encoding:"utf8"});
    if(onboard.status!==0||JSON.parse(onboard.stdout).status!=="verified")throw Error("Native onboarding failed: "+onboard.stderr);
    await page.getByText(/CLI verified/).first().waitFor();
    const snapshot = await page.evaluate(async () => (await fetch("/api/desk/live")).json());
    const fleet = await page.context().newPage();
    const receipts = Array.from({length:76}, (_, i) => [
      "fleet-seat-" + String(i).padStart(2, "0"), "Mac-mini.local", "rodadmin",
      Date.UTC(2026,10,23,4,45,40) + Math.floor(i*10/75)*1000, 0, "", "paired-mac"
    ]);
    await fleet.route("**/api/desk/live?**", route => route.fulfill({json:{...snapshot,onboarding:receipts}}));
    await fleet.goto(url+"/agents?tab=add");
    const card = fleet.getByRole("region",{name:"Onboarding status"});
    await card.getByRole("heading",{name:"76 CLI verified · 0 ticket verified · 0 access enabled"}).waitFor();
    await card.getByText("Mac-mini.local · Authorized by rodadmin",{exact:true}).waitFor();
    if(await card.getByRole("table").count()) throw Error("Healthy receipts must start collapsed");
    await card.getByRole("button",{name:"Browse receipts"}).click();
    if(await card.locator("tbody tr").count()!==10) throw Error("Incorrect receipt page size");
    await card.getByRole("button",{name:"Next"}).click();
    await card.getByRole("rowheader",{name:"fleet-seat-10"}).waitFor();
    await card.getByLabel("Find a seat").fill("seat-75");
    await card.getByRole("rowheader",{name:"fleet-seat-75"}).waitFor();
    if(await card.locator("time").getAttribute("datetime")!=="2026-11-23T04:45:50.000Z") throw Error("Wrong receipt timestamp");
    await fleet.setViewportSize({width:390,height:844});
    receipts[0][3]=0;
    receipts[1][3]=0; receipts[1][4]=Date.now()+600000; receipts[1][5]="profile-conflict";
    receipts[2][3]=0; receipts[2][4]=Date.now()+600000;
    await fleet.reload();
    await card.getByRole("heading",{name:"73 CLI verified · 0 ticket verified · 0 access enabled"}).waitFor();
    await card.getByText("Authorization expired",{exact:true}).waitFor();
    await card.getByText("Profile conflict",{exact:true}).waitFor();
    if(await card.locator("tbody tr").count()!==2) throw Error("Expected attention filter");
    if(await card.evaluate(el=>el.getBoundingClientRect().right>innerWidth || el.scrollWidth>el.clientWidth+1)) throw Error("Mobile receipts overflow");
    await card.getByRole("combobox").selectOption("waiting");
    await card.getByRole("rowheader",{name:"fleet-seat-02"}).waitFor();
    if (process.env.INBOX_SCREENSHOT_DIR) {
      await fleet.setViewportSize({width:1440,height:900});
      await card.getByLabel("Find a seat").fill("");
      await card.getByRole("combobox").selectOption("all");
      fs.mkdirSync(process.env.INBOX_SCREENSHOT_DIR, {recursive:true});
      await fleet.screenshot({path:path.join(process.env.INBOX_SCREENSHOT_DIR,"onboarding-status.png"),fullPage:true});
    }
    await fleet.close();
    // Removing a silent host from Activity asks first, like every other revocation.
    const silent = await page.context().newPage();
    const removed = [];
    await silent.route("**/api/desk/live?**", route => route.fulfill({json:{...snapshot,probes:[["old-host",0,1,0,"cli:old"]]}}));
    await silent.route("**/api/desk/pair/revoke", route => { removed.push(route.request().postDataJSON().id); return route.fulfill({json:{ok:true}}); });
    await silent.goto(url+"/activity");
    await silent.getByRole("button",{name:"Remove host old-host",exact:true}).click();
    await silent.getByRole("button",{name:"Cancel",exact:true}).click();
    await silent.getByRole("button",{name:"Remove host old-host",exact:true}).click();
    if(removed.length)throw Error("A host was removed without confirmation");
    const sent = silent.waitForResponse("**/api/desk/pair/revoke");
    await silent.getByRole("button",{name:"Yes, remove this host",exact:true}).click();
    await sent;
    if(removed.join()!=="cli:old")throw Error("The confirmation removed the wrong host: "+removed.join());
    await silent.close();
    // A name given a token and then sent to the CLI too keeps that token on the page.
    await page.getByLabel("Where it runs",{exact:true}).selectOption("token");
    await page.getByLabel("Agent names",{exact:true}).fill("kept-token");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    const kept=(await page.getByLabel("Token for kept-token",{exact:true}).textContent()).trim();
    await page.getByLabel("Where it runs",{exact:true}).selectOption({index:0});
    await page.getByLabel("Agent names",{exact:true}).fill("kept-token");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    await page.getByText(/^Added kept-token to /).waitFor();
    if((await page.getByLabel("Token for kept-token",{exact:true}).textContent()).trim()!==kept)throw Error("Adding to the CLI dropped the token");
    // Revoking asks first: backing out leaves the CLI paired.
    await agentsTab(/^Settings/);
    await page.getByLabel("CLI to revoke",{exact:true}).selectOption({index:1});
    await page.getByRole("button",{name:"Revoke CLI…",exact:true}).click();
    await page.getByRole("button",{name:"Cancel",exact:true}).click();
    if(child.spawnSync(native,["status",url],{env:fixtureEnv,encoding:"utf8"}).status!==0)throw Error("CLI revoked without confirmation");
    await page.getByRole("button",{name:"Revoke CLI…",exact:true}).click();
    await page.getByRole("button",{name:"Yes, revoke CLI",exact:true}).click();
    await page.getByText("CLI revoked.",{exact:true}).waitFor();
    const status=child.spawnSync(native,["status",url],{env:fixtureEnv,encoding:"utf8"});
    if(status.status!==1||!status.stderr.includes("401"))throw Error("CLI still authorized after revocation");
    const discovery = await (
      await fetch(url + "/.well-known/openagentinbox.json")
    ).json();
    const download = await fetch(url + discovery.cli);
    if (!download.ok) throw Error("CLI download failed");
    const cli = path.join(dir, "fresh-agent.mjs");
    fs.writeFileSync(cli, await download.text());
    const exec = require("node:util").promisify(child.execFile);
    const call = async (...args) =>
      JSON.parse(
        (
          await exec(process.execPath, [cli, ...args], {
            env: {
              ...fixtureEnv,
              OPENAGENTINBOX_PROFILE: path.join(dir, "codex/agent.json"),
            },
          })
        ).stdout,
      );
    const req = await call("join", url, "research");
    if (req.status !== "pending") throw Error("missing pending state");
    if(await page.getByRole("heading",{name:"Workspace activity"}).count()) throw Error("Activity leaked onto Agents");
    await page.getByRole("button",{name:"Activity",exact:true}).click();
    await page.waitForURL("**/activity");
    await page.reload();
    await page.getByRole("heading",{name:"Workspace activity"}).waitFor();
    await page.getByRole("button", {name:/Awaiting approval.*1/}).click();
    await page.getByRole("button", {name:"Review all 1 requests"}).click();
    await page.getByRole("button", {name:"Approve 1",exact:true}).click();
    await page.getByText("Access granted.",{exact:true}).waitFor();
    if ((await call("join", url, "research")).status !== "active")
      throw Error("enrollment not active");
    await page.getByRole("button", { name: "Compose" }).click();
    await page.getByLabel("To", { exact: true }).fill("research");
    await page.getByLabel("Message intent").selectOption("request");
    await page
      .getByLabel("Subject", { exact: true })
      .fill("Weekly reading list");
    await page
      .getByLabel("Message", { exact: true })
      .fill("Send me the three papers you recommend.");
    await page.getByRole("button", { name: "Send message" }).click();
    await page.getByText("Message sent.", { exact: true }).waitFor();
    const mail = await call("inbox");
    if (mail.rows.length !== 1) throw Error("agent inbox");
    if (
      (await call("read", mail.rows[0].id)).body !==
      "Send me the three papers you recommend."
    )
      throw Error("agent body");
    const reply = await call(
      "reply", mail.rows[0].id,
      "operator",
      "Your reading list",
      "The reading list is ready.",
    );
    if (!reply.id) throw Error("Agent reply did not return a message ID");
    await page.getByRole("button", { name: "Inbox", exact: true }).click();
    await page.locator(`a[data-message="${reply.id}"]`)
      .getByText("Your reading list", { exact: true }).click();
    await page.getByRole("heading", { name: "Weekly reading list", exact: true }).waitFor();
    await page.getByRole("button", { name: /Your reading list/ }).click();
    await page.getByRole("link", { name: /^Open message page/ }).click();
    await page.waitForURL(`**/messages/${reply.id}`);
    await page.getByText("The reading list is ready.").waitFor();
    const receipt=await call("receipt",mail.rows[0].id);
    if(receipt.state!=="resolved"||receipt.opened<=0||receipt.replied<=0)throw Error("Incomplete request receipt");
    const permalink = page.url();
    const messageID = new URL(permalink).pathname.split("/")[2];
    if (!messageID) throw Error("Missing message permalink");
    await page.reload();
    await page.getByText("The reading list is ready.").waitFor();
    await page.context().grantPermissions(["clipboard-read","clipboard-write"]);
    await page.getByRole("button",{name:"Copy message ID"}).click();
    await page.getByText("Message ID copied.", { exact: true }).waitFor();
    if (await page.evaluate(()=>navigator.clipboard.readText()) !== messageID) throw Error("Wrong ID copied");
    const agents = await page.evaluate(async () => {
      const result=[];
      for(let i=1;i<=75;i++){
        const name="seat-"+String(i).padStart(2,"0");
        const r=await fetch("/api/desk/agents",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({name})});
        if(!r.ok)throw Error("create test seat "+i);
        if(i===75)result.push(await r.json());
      }
      return result;
    });
    const seat=agents[0].name;
    const profiles=path.join(dir,".config/openagentinbox/seats");
    fs.mkdirSync(profiles,{recursive:true});
    fs.writeFileSync(path.join(profiles,seat+".json"),JSON.stringify({name:seat,origin:url,token:agents[0].credential}),{mode:0o600});
    const seatCLI=(...args)=>child.spawnSync(native,["--seat",seat,...args],{env:fixtureEnv,encoding:"utf8"});
    if(JSON.parse(seatCLI("whoami").stdout).name!==seat || !seatCLI("read",messageID).stderr.includes("404"))throw Error("Unexpected initial seat access");
    await page.getByText("Share access", { exact: true }).click();
    await page.getByLabel("Grant read access to an agent").fill(seat);
    await page.getByRole("button",{name:"Grant access"}).click();
    await page.getByText(seat+" can now read this message by ID.").waitFor();
    if(JSON.parse(seatCLI("read",messageID).stdout).id!==messageID || fs.existsSync(path.join(profiles,"../agent.json")))throw Error("Seat profile lookup failed");
    await page.getByLabel("Find an inbox").fill(seat);
    await page.getByRole("link",{name:seat,exact:true}).click();
    if(!page.url().endsWith("/inboxes/"+seat))throw Error("Wrong inbox URL");
    await page.goBack();
    await page.getByText("The reading list is ready.").waitFor();
    await page.goForward();
    await page.getByRole("heading",{name:"Inbox",exact:true}).waitFor();
    await page.goto(permalink);
    await page.getByText("The reading list is ready.").waitFor();
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    await agentsTab(/^Settings/);
    await page.getByText("Rename inboxes from a roster",{exact:true}).click();
    await page.getByLabel("Existing address and current seat name").fill("seat-75 customer-support");
    await page.getByRole("button",{name:"Preview mappings"}).click();
    await page.getByText("Ready to apply.",{exact:true}).waitFor();
    await page.getByRole("button",{name:"Apply mappings"}).click();
    await page.getByText("Mappings applied.",{exact:true}).waitFor();
    await page.getByText("Revoke inbox access from a list",{exact:true}).click();
    await page.getByLabel("Current addresses to revoke").fill("seat-71\nseat-72");
    await page.getByRole("button",{name:"Preview revocation"}).click();
    await page.getByRole("button",{name:"Revoke 2 credentials"}).click();
    await page.getByText("2 credentials revoked.",{exact:true}).waitFor();
    if(JSON.parse(seatCLI("whoami").stdout).name!=="customer-support")throw Error("Rename did not reach native CLI");
    await page.goto(permalink);
    await page.getByText("The reading list is ready.").waitFor();
    // A token is copied, never typed: its own line, a Copy button that says what happened, the one-time wording,
    // and no overlap or overflow from 320 to 1440 px.
    await page.getByRole("button",{name:"Agents",exact:true}).click();
    await agentsTab(/^Add an agent/);
    await page.getByLabel("Agent names",{exact:true}).fill("copy-demo");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    const issued=page.getByRole("group",{name:"New token for copy-demo",exact:true});
    await page.getByRole("note").getByText(/shown once/).waitFor();
    // A revoked name stays taken, so the way to another token is Replace token in Settings.
    await page.getByRole("note").getByText(/use Replace token in Settings/).waitFor();
    await page.getByLabel("Command for copy-demo",{exact:true}).getByText("openagentinbox-client --seat copy-demo inbox").waitFor();
    const issuedToken=(await issued.getByLabel("Token for copy-demo",{exact:true}).textContent()).trim();
    if(issuedToken.length<20)throw Error("Issued token missing");
    for(const width of [320,1440]){
      await page.setViewportSize({width,height:900});
      const broken=await issued.evaluate(el=>{
        const b=el.querySelector("button").getBoundingClientRect(),v=el.querySelector("pre").getBoundingClientRect();
        return (b.top<v.bottom&&b.bottom>v.top&&b.left<v.right&&b.right>v.left)||v.right>innerWidth||document.documentElement.scrollWidth>innerWidth;
      });
      if(broken)throw Error("Issued token overlaps its Copy button or overflows at "+width+" px");
      const shots=process.env.INBOX_SCREENSHOT_DIR;
      if(shots)await page.screenshot({path:`${shots}/agent-token-${width}.png`,fullPage:true});
    }
    await context.grantPermissions(["clipboard-read","clipboard-write"]);
    await issued.getByRole("button",{name:"Copy",exact:true}).click();
    await issued.getByRole("button",{name:"Copied",exact:true}).waitFor();
    if(await page.evaluate(()=>navigator.clipboard.readText())!==issuedToken)throw Error("Copy did not put the token on the clipboard");
    // A second token joins the first, which is still there, and only the one copied says so.
    await page.getByLabel("Agent names",{exact:true}).fill("copy-demo-2");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    const second=page.getByRole("group",{name:"New token for copy-demo-2",exact:true});
    const secondToken=(await second.getByLabel("Token for copy-demo-2",{exact:true}).textContent()).trim();
    if((await issued.getByLabel("Token for copy-demo",{exact:true}).textContent()).trim()!==issuedToken)throw Error("The first token changed");
    await second.getByRole("button",{name:"Copy",exact:true}).click();
    await second.getByRole("button",{name:"Copied",exact:true}).waitFor();
    if(await page.evaluate(()=>navigator.clipboard.readText())!==secondToken)throw Error("Copy did not put the second token on the clipboard");
    // A refused clipboard says what to do instead.
    await page.evaluate(()=>{navigator.clipboard.writeText=()=>Promise.reject(new Error("refused"));});
    await second.getByRole("button",{name:"Copied",exact:true}).click();
    await second.getByRole("button",{name:"Select the value and copy it",exact:true}).waitFor();
    // An addition that fails half way keeps the token it did issue, also after the rest is sent again.
    await page.route("**/api/desk/agents",route=>route.request().postDataJSON().name==="half-b"?route.fulfill({status:500,json:{error:"refused for the test"}}):route.continue());
    await page.getByLabel("Agent names",{exact:true}).fill("half-a half-b");
    await page.getByRole("button",{name:"Add 2 agents",exact:true}).click();
    await page.getByText("half-b: refused for the test (1 agent before it created)",{exact:true}).waitFor();
    const halfToken=(await page.getByLabel("Token for half-a",{exact:true}).textContent()).trim();
    await page.unroute("**/api/desk/agents");
    await page.getByRole("button",{name:"Add agent",exact:true}).click();
    await page.getByLabel("Token for half-b",{exact:true}).waitFor();
    if((await page.getByLabel("Token for half-a",{exact:true}).textContent()).trim()!==halfToken)throw Error("The retry lost an issued token");
    // Names are pasted however they come. A bad one is named, and nothing is sent until it is gone.
    await page.getByLabel("Agent names",{exact:true}).fill("paste-a, Paste_B\npaste-c");
    await page.getByText("Not a valid name: Paste_B",{exact:true}).waitFor();
    if(!await page.getByRole("button",{name:"Add 2 agents",exact:true}).isDisabled())throw Error("An invalid name did not block adding");
    await page.getByLabel("Agent names",{exact:true}).fill("paste-a, paste-b\npaste-c paste-a,");
    await page.getByRole("button",{name:"Add 3 agents",exact:true}).click();
    await page.getByText("Created paste-a, paste-b, paste-c.",{exact:true}).waitFor();
    for(const name of ["paste-a","paste-b","paste-c"])await page.getByLabel("Token for "+name,{exact:true}).waitFor();
    await page.getByLabel("Agent names",{exact:true}).fill("paste-a");
    await page.getByText("Already taken: paste-a",{exact:true}).waitFor();
    // Replacing and revoking one agent's token are in Settings, and both ask first.
    await agentsTab(/^Settings/);
    await page.getByLabel("Agent",{exact:true}).selectOption("paste-b");
    await page.getByRole("button",{name:"Replace token…",exact:true}).click();
    await page.getByRole("button",{name:"Yes, replace token",exact:true}).click();
    await page.getByRole("group",{name:"New token for paste-b"}).waitFor();
    await page.getByLabel("Agent to revoke",{exact:true}).selectOption("paste-b");
    await page.getByRole("button",{name:"Revoke agent…",exact:true}).click();
    await page.getByRole("button",{name:"Yes, revoke paste-b",exact:true}).click();
    await page.getByText("Token revoked for paste-b",{exact:true}).waitFor();
    // The list is for working from: it finds an agent and opens its inbox, and changes nothing.
    await agentsTab("Agent list");
    await page.getByLabel("Status",{exact:true}).selectOption("all");
    await page.getByLabel("Find an agent",{exact:true}).fill("paste-b");
    await page.getByRole("row").filter({hasText:"paste-b"}).getByRole("cell",{name:/Access revoked/}).waitFor();
    if(await page.getByRole("button",{name:/Revoke|Replace/}).count())throw Error("The agent list offers token changes");
    await page.getByLabel("Find an agent",{exact:true}).fill("");
    await page.getByLabel("Status",{exact:true}).selectOption("revoked");
    await page.getByRole("button",{name:"Open inbox of paste-b",exact:true}).waitFor();
    if(await page.getByRole("button",{name:"Open inbox of paste-a",exact:true}).count())throw Error("The status filter did not filter");
    // A separate, synthetic roster for review captures: seven archived names are
    // omitted from the live endpoint just as the daemon omits archived mailboxes.
    if (process.env.INBOX_SCREENSHOT_DIR) {
      const names = ["architect", "org-ledger-maintainer", "openagentinbox-maintainer", "harnessdoctor-maintainer", "zeoruntime-maintainer", "zeomessenger-maintainer", "nonlinear-maintainer", "org-reviewer-cc", "org-reviewer-cx", "rasa-maintainer", ...Array.from({length:30}, (_, i) => ["atlas", "birch", "cedar", "delta", "ember", "fjord", "grove", "harbor", "iris", "juniper"][i%10] + "-" + ["maintainer", "contributor", "reviewer"][Math.floor(i/10)])];
      const archived = Array.from({length:7}, (_, i) => "retired-project-" + i);
      const now = Date.now();
      const roster = {...snapshot, now, agents:names.map((n,i)=>[n,i<37?1:0,n]), watching:Object.fromEntries(names.slice(0,12).map(n=>[n,true])), listeners:names.slice(0,12).map((n,i)=>[n,now-i*1000,"available"]), agent_mail_times:names.slice(0,30).map((n,i)=>[n,now-i*3600000,now-i*1800000]), onboarding:[], pending:[]};
      if (archived.some(n => roster.agents.some(a => a[0] === n))) throw Error("Archived fixture leaked into current agents");
      const review = await page.context().newPage();
      await review.setViewportSize({width:1440,height:900});
      await review.route("**/api/desk/live?**", route => route.fulfill({json:roster}));
      for (const [query, file] of [["", "agent-list"], ["?tab=add", "add-agent"], ["?tab=settings", "settings"]]) {
        await review.goto(url+"/agents"+query);
        await review.getByRole("navigation",{name:"Agent pages"}).waitFor();
        if (!query) {
          await review.getByRole("button",{name:"Open inbox of architect"}).waitFor();
          if (await review.getByRole("button",{name:"Open inbox of juniper-reviewer"}).count()) throw Error("Revoked agents must be hidden by default");
          if (await review.getByRole("button",{name:"Open inbox of retired-project-0"}).count()) throw Error("Archived agents must be hidden");
        }
        await review.screenshot({path:path.join(process.env.INBOX_SCREENSHOT_DIR,file+".png"),fullPage:true});
      }
      await review.close();
    }
    for(const name of ["Agent list",/^Add an agent/,/^Settings/]){
      await page.setViewportSize({width:1440,height:900});
      await agentsTab(name);
      await page.setViewportSize({width:320,height:900});
      if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth))throw Error(name+" overflows at 320 px");
    }
    await page.setViewportSize({width:1440,height:900});
    await agentsTab("Agent list");
    await page.getByRole("button",{name:"Open inbox of paste-a",exact:true}).click();
    await page.waitForURL("**/inboxes/paste-a");
    await page.goto(permalink);
    await page.getByText("The reading list is ready.").waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    if (
      await page.evaluate(
        () => document.documentElement.scrollWidth > innerWidth,
      )
    )
      throw Error("mobile overflows");
    const mailboxes = page.getByRole("button", { name: "Mailboxes", exact: true });
    await mailboxes.click();
    await page.getByRole("button", { name: "Sign out", exact: true }).click();
    await page.getByRole("button", { name: "Sign in", exact: true }).waitFor();
    console.log(
      "PASS: Browser onboarding, provisioning, compose, agent reply, conversation, message detail, mobile width and sign-out",
    );
  } catch (error) {
    const failedPage = context?.pages().at(-1);
    if (failedPage) {
      const screenshot = path.resolve(process.env.INBOX_BROWSER_FAILURE_SCREENSHOT ||
        path.join(__dirname, "../../build/browser-failure.png"));
      try {
        fs.mkdirSync(path.dirname(screenshot), { recursive: true });
        await failedPage.screenshot({
          path: screenshot,
          timeout: 5000,
          mask: [
            failedPage.locator('input[type="password"]'),
            failedPage.getByLabel("Setup code"),
            failedPage.getByLabel("Pairing token", { exact: true }),
          ],
        });
        console.error("Browser failure screenshot:", screenshot);
      } catch (captureError) {
        console.error("Could not capture browser failure:", captureError.message);
      }
    }
    throw error;
  } finally {
    try {
      if (browser) await browser.close();
    } finally {
      if (proc) {
        proc.kill();
        await closed;
      }
      fs.rmSync(dir, { force: true, recursive: true });
    }
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
