# Molo monetization vs Apple and Google store rules (checked 2026-12-03)

**How sure each point is:**
- **[V]**: checked against the live policy text today.
- **[S]**: from reliable secondary coverage.
- **[U]**: from memory or my own reading of a rule, not checked. Confirm before relying on it.

**Bottom line:** the WinRAR model (everything free, gentle reminders, lifetime "supporter" purchases) is allowed on both stores. Two things in the original plan conflict with the rules:
- **Charging $1.99 for "instant push"** runs into Apple guideline 4.10, which bans monetizing push notifications.
- **Naming a paid tier "unlimited devices" when devices are already unlimited** misleads buyers. It breaks Apple 2.3 and 5.6, and Google's Deceptive Behavior policy.

## Key rule texts

**Apple App Store Review Guidelines** (live page; it shows no "last updated" date):
- **3.1.1 [V]**
  - "If you want to unlock features or functionality within your app … you must use in-app purchase. Apps may not use their own mechanisms to unlock content or functionality, such as license keys, … QR codes".
  - "Apps may use in-app purchase currencies to enable customers to 'tip' the developer".
  - "you should make sure you have a restore mechanism for any restorable in-app purchases."
- **3.1.3(b) Multiplatform Services [V]:** apps "may allow users to access content, subscriptions, or features they have acquired in your app on other platforms or your web site … provided those items are also available as in-app purchases within the app."
- **3.1.1(a) and 3.1.3 [V]:** outside the US storefront, apps "may not include buttons, external links, or other calls to action that direct customers to purchasing mechanisms other than in-app purchase". The US storefront is exempt ("this prohibition does not apply"). Messages sent outside the app to your own users are allowed.
- **4.10 Monetizing Built-In Capabilities [V]:** "You may not monetize built-in capabilities provided by the hardware or operating system, such as Push Notifications".
- **4.5.4 [V]:** push must not be required for the app to work. Push must not be used for promotions "unless customers have explicitly opted in … via consent language displayed in your app's UI", and there must be an in-app opt-out.
- **5.6 [V]:** apps must never "trick them into making unwanted purchases … charge for features or content that are not delivered, or engage in any other manipulative practices". "Repeated manipulative or misleading behavior" leads to removal from the Developer Program.
- **5.6.1 [V]:** "Use the provided API to prompt users to review your app … we will disallow custom review prompts."
- **2.3.2 [V]:** the description and screenshots must "clearly indicate whether any featured items … require additional purchases".
- **3.2.1(vi) and 3.2.2(iv) [V]:** only Apple-approved nonprofits may fundraise in an app, and they must support Apple Pay. Anyone else may collect charity money only outside the app.
- **4.2.7 Remote Desktop Clients [V]:** apps that mirror specific software or services (not the whole host device) must connect only over the local network, among other limits. A generic mirror of the whole device is not covered. Make sure Molo's review notes describe it as a generic remote client of devices the user owns.

**Google Play Payments policy** ([answer/9858738](https://support.google.com/googleplay/android-developer/answer/9858738)):
- **[V]** Play Billing is required for "app functionality or content (such as an ad-free version of an app or new features not available in the free version)".
- **[V]** The only exemption that fits donations is "tax exempt donations". There is no separate rule for tips. **[U]** So a tip or supporter purchase made inside the app counts as digital content and must use Play Billing.
- **[V]** Anti-steering: "apps may not lead users to a payment method other than Google Play's billing system", except through the alternative billing and external offers programs.
- **[V] Payments FAQ** ([answer/10281818](https://support.google.com/googleplay/android-developer/answer/10281818)): "Google Play allows any app to be consumption-only … access content paid for somewhere else." Outside the app you may tell users about other ways to pay.

## (1) "Supporter" purchases that unlock nothing, or only remove reminders or cosmetics

- **Apple: allowed.**
  - Tipping is explicitly allowed (3.1.1). Removing reminders, alternate app icons, themes and badges count as features, so they must be in-app purchases anyway, which they are.
  - **[U]** Tip jars are usually consumables, but one-time non-consumable "supporter" purchases are common and get approved. Individual reviewers sometimes question a purchase that "does nothing". Giving each tier a small real perk (reminders gone forever, an icon or theme, a badge, a name in the credits) avoids that and makes it a restorable non-consumable.
- **Google: allowed through Play Billing.** No policy bans a cosmetic-only or tip purchase. **[U]** Under the policy text it is "app content", so it must use Play Billing.
- **Wording to avoid:**
  - Anything that implies a free feature is paid: "Unlock instant push", "Unlimited devices", "Pro", "Full version", "Premium features", "Upgrade". In a free-for-all model each of these is a false promise (2.3, 5.6 "charge for features … not delivered", Google Deceptive Behavior and Misrepresentation).
  - Charity words such as "donate" or "donation". They suggest a tax-deductible gift (3.2.2). Use "Support", "Tip" or "Thank you".
  - Fake urgency or a fake discount ("only today", a crossed-out price).
- **Wording that works:**
  - Tier names: "Coffee / Pizza / Patron" or "Supporter / Big supporter / Patron".
  - Each description says plainly: "Everything in Molo stays free. This is a thank-you. You get: no more reminders, X icon, Y badge."

## (2) In-app reminder prompts

- **Neither store sets a frequency limit for self-promotion. [V for Apple's text]**
- **What applies on Apple:**
  - 5.6: no manipulative practices.
  - 2.3 and 5.6: reminders must not suggest a feature is about to be locked.
  - 4.5.4: no promotional push without explicit opt-in. **Never send the "please support" reminders as push notifications**, in-app only.
  - 5.6.1: any "rate us" variant must use `SKStoreReviewController` / `RequestReviewAction`, never a custom rating dialog. The system shows that prompt at most about 3 times a year. **[S]**
- **What applies on Google:**
  - The Disruptive Ads policy covers ads, not your own purchase screens. **[U]** But a reminder that is hard to close, full-screen or interrupting can still be treated as Deceptive Behavior or a poor experience.
  - The Ratings and Reviews policy bans rewarding ratings. **[U]** Never tie a perk to leaving a review.
  - Use the In-App Review API; Google sets its own quota.
- **Safe practice:**
  - Never block a feature or force a wait.
  - Always show a visible "Not now".
  - No reminder during first use or during a critical flow (an active remote session, an alert).
  - At most about once every 1–2 weeks of active use; triggered by something good (for example the 50th session or 30 days of use), not by app launch.
  - One reminder at a time, with variants rotating.
  - Stop forever after any purchase, plus an optional "remind me in 3 months".
  - No guilt-tripping or countdowns. Light "UwU" humour is fine.

## (3) If purchases unlock real features (instant push, device count)

- **They must be in-app purchases on both stores [V].** Apple 3.1.1; Google "app functionality … new features not available in the free version".
- **Instant push specifically: Apple 4.10 is the main risk.** Charging for "push notifications" is named outright.
  - **[U]** Selling "real-time alerts through our relay service" as a server service has a defensible case: the relay is a server service you run (Pushover sells its service one-time per platform). But a reviewer may simply read "faster notifications costs $1.99" as monetizing push.
  - The free-for-all design avoids this completely. Recommend keeping push free.
- **A purchase made on one platform can be honored everywhere: allowed on both stores.**
  - Apple 3.1.3(b) [V]: the iOS app may honor purchases made on Android or the web panel, as long as the same items are also sold as in-app purchases in the iOS app.
  - Google's consumption-only FAQ [V]: content paid for elsewhere may be honored. Since the app also sells through Play Billing, there is no conflict.
- **Constraints for the design** (entitlement signed by the relay, stored on the user's own server):
  - Entitlements must be **account-bound and granted by the server**, never a key or code the user types or scans. 3.1.1 bans "license keys, QR codes" for unlocking. **[V]**
  - The relay must check each receipt on the server: App Store Server API JWS transactions and Play Developer API `purchases.products`. **[U]**
  - On refunds it must revoke the entitlement: App Store Server Notifications `REFUND` and the Google Voided Purchases API. **[U]**
  - Google: acknowledge each purchase within 3 days or it is refunded automatically. **[U, well known]**
  - Neither app may say "buy it cheaper on the web" or link to the web purchase, except on the Apple US storefront and in Google's program regions (see (5)).
- **Selling on the self-hosted web panel (Stripe or similar): allowed [V for both stores' rules].** Apple 3.1.3(b) with a matching in-app purchase; Google's FAQ allows paying outside the app. The apps simply must not steer users there.
- **Fees [U]:** Apple Small Business Program 15%. Google 15% on the first $1M a year.

## (4) Restore purchases and Family Sharing

- **Apple:**
  - 3.1.1 requires a restore mechanism [V]. In practice reviewers reject non-consumables without a visible "Restore Purchases" control **[S]**. Use `AppStore.sync()` (StoreKit 2) and also re-check `Transaction.currentEntitlements` at launch.
  - **[U]** Family Sharing can be turned on per non-consumable in App Store Connect and cannot be turned off afterwards. Good fit for supporter tiers (generous, costs you nothing).
  - Consumable tip-jar purchases are not restorable and cannot be shared.
- **Google:**
  - **[U]** No required "Restore" button. Query owned purchases with `queryPurchasesAsync` on every launch. A "Restore" button that does this is still good practice.
  - **[U]** Play Family Library does not share in-app purchases, so supporter tiers are per Google account.
  - **[U]** A minimum Play Billing Library version is enforced on a yearly cycle. Check the current deadline.
- With the account entitlements from (3), "restore" also works across platforms through the relay account.

## (5) GitHub Sponsors or Open Collective for the open-source server and web panel

- **The server repo, README and web panel: no restriction.** They are not in any store, so link GitHub Sponsors, Open Collective or Ko-fi freely. Store payment rules only cover apps and their metadata.
- **A link inside the iOS app:**
  - **Outside the US storefront: not allowed.** Money to an individual developer or project is a tip for 3.1.1, not a nonprofit donation (3.2.1(vi) needs an Apple-approved nonprofit plus Apple Pay). **[U]** Open Source Collective is a 501(c)(6), not a 501(c)(3), so it would not qualify.
  - **[S]** Apple often rejects "Buy me a coffee" and Sponsors links.
  - **US storefront:** allowed since the Epic v. Apple injunction (April 30, 2025). The guideline text [V] says steering limits do not apply there. Status of Apple's commission on linked purchases:
    - **[S]** Dec 2025: the Ninth Circuit upheld the contempt finding but said a cost-based commission may be allowed and sent the amount back to the district court.
    - **[S]** April 2026: the Ninth Circuit lifted the stay that had let Apple keep its commission terms during its appeal.
    - **[S]** May 2026: Apple petitioned the Supreme Court.
    - **[U]** The outcome is unknown. Today a US-storefront link should be free of any commission.
  - **EU (DMA):** only through the StoreKit External Purchase Link entitlement, with Apple's EU fees. **[U]** The EU terms were reworked in 2025 into store services and core technology fee tiers; exact percentages not checked. Not worth it for a tip link.
  - **Japan:** **[U]** Smartphone Act changes from Dec 2025 also allow links with fees. Not checked.
- **A link inside the Android app:**
  - **Outside the US and EEA programs: not allowed.** GitHub Sponsors is not a "tax exempt donation" **[U interpretation]**, so it counts as steering.
  - **US:** **[S]** since late Oct 2025 (Epic v. Google injunction, Supreme Court refused a stay) Google allows external links and alternative billing through programs launched Dec 9, 2025. Program requirements from Jan 28, 2026; transaction reporting and service fees from about July 2026; obligations last until 2027 or later (sources differ).
  - **EEA:** external offers program with a declaration form [S].
- **Safe pattern on both stores:**
  - The in-app "Support" screen sells only store purchases.
  - The About screen links to the GitHub repo or website with no money call to action. **[U]** Usually tolerated as long as the app does not say "sponsor us there".
  - Ask for sponsorship outside the app (README, website, release notes, email to your own users), which both stores explicitly allow.

## (6) Free but rate-limited relay push vs paid instant push

- **Paid instant push on Apple:** risk under 4.10. Also 4.5.4: push must not be required for the app to work, which is fine since the app works without it.
- **Free but rate-limited push for everyone (to protect relay costs): no issue**, as long as nothing is sold as "faster or unthrottled push".
- **Google** has no 4.10 equivalent **[U]**, so paid instant push is fine there. But different rules per platform make the cross-platform entitlement design harder.
- **Recommendation:** instant push free for everyone, with a fair-use rate limit described as anti-abuse (documented, the same for paid and free users). Do not make the rate limit something purchases lift.
- **[U]** If heavy users really cost money, an optional "relay supporter" tip is the safer framing than gating speed.

## (7) Risk of being flagged as misleading if the free version has everything

- **Low risk**, as long as:
  - Purchase names and descriptions state honestly that they unlock nothing essential (2.3.2, 5.6).
  - The App Store and Play listings say "Free. Optional support purchases."
  - Each tier delivers what its description promises (icon, badge, no reminders).
- **"Free" plus purchases is normal** and labelled "In-App Purchases" by the stores automatically.
- **The real risk** is purchases named after features that are already free ("Unlimited devices" when devices are unlimited). That counts as charging for something not delivered (5.6; Google Misrepresentation). Rename those.
- **[U]** Apple 5.6.4 lists "excessive refund requests" as a quality signal. Unclear tiers cause refunds.
- **Reviewer access:** put in the App Review notes that every feature is free and the purchases are supporter tips with cosmetic perks. Give the reviewer a demo server, since the app needs the user's own VPS.

## Suggested tier grid (all lifetime, all optional, every tier silences the reminders)

| Price | Name | Perks |
|---|---|---|
| $1.99 | Coffee | Reminders off, "supporter" badge |
| $4.99 | Pizza | + alternate app icons and themes |
| $14.99 | Patron | + all cosmetics, name in the credits (opt-in), early-access channel |
| Optional | Tip jar (consumables, e.g. $0.99 / $2.99 / $9.99) | Repeat thank-yous, no perks |

- Turn on Family Sharing for the non-consumable tiers.
- Entitlements are tied to the relay account, so they carry over to Android and the web panel. The panel shows the badge. If the panel sells tiers itself, it does so with its own checkout, never linked from the apps.

## Sources
- https://developer.apple.com/app-store/review/guidelines/ (3.1.1, 3.1.1(a), 3.1.3, 3.1.3(b), 3.2.1(vi), 3.2.2(iv), 4.2.7, 4.5.4, 4.10, 2.3.x, 5.6.x, read 2026-12-03)
- https://support.google.com/googleplay/android-developer/answer/9858738 (Payments policy)
- https://support.google.com/googleplay/android-developer/answer/10281818 (Payments policy FAQ, consumption-only)
- https://support.google.com/googleplay/android-developer/answer/15582165 (US programs after the Epic injunction)
- https://engadget.com/big-tech/supreme-court-denies-googles-request-to-pause-play-store-changes-while-it-appeals-epic-case-121502132.html
- https://technologylaw.fkks.com/post/102lroc/google-allows-external-payments-following-upheld-injunction
- https://www.fenwick.com/insights/publications/ninth-circuit-largely-upholds-ruling-in-epic-v-apple
- https://www.macrumors.com/2026/04/29/epic-games-wins-reversal-app-store-fee-battle/
- https://daringfireball.net/linked/2026/05/22/ninth-circuit-epic-v-apple