import SwiftUI

/// The colours of internal/appui/tokens.go.
struct LiveCardColors {
    let ground, text, soft, faint, fill, track: Color
    let accent, ink, code, good, fault: Color
    private let need: Color

    init(_ scheme: ColorScheme, grey: Bool) {
        let dark = scheme == .dark
        func pick(_ light: UInt32, _ night: UInt32, _ greyLight: UInt32, _ greyNight: UInt32) -> Color {
            let v = grey ? (dark ? greyNight : greyLight) : (dark ? night : light)
            return Color(red: Double(v >> 16 & 0xff) / 255, green: Double(v >> 8 & 0xff) / 255, blue: Double(v & 0xff) / 255)
        }
        ground = pick(0xffffff, 0x191925, 0xffffff, 0x151518)
        text = pick(0x191924, 0xeeeef2, 0x111113, 0xededef)
        soft = pick(0x50505c, 0xb8b8c5, 0x505159, 0xb4b4bb)
        faint = pick(0x5f5f6b, 0x9c9dab, 0x5f6067, 0x98989f)
        accent = pick(0x795bce, 0xb8a1f5, 0x2f63e6, 0x7aa5ff)
        ink = pick(0xffffff, 0x171227, 0xffffff, 0x0b1430)
        code = pick(0x2f5fc4, 0x8ab4ff, 0x2f63e6, 0x7aa5ff)
        need = pick(0xa04d12, 0xf5ab71, 0x985005, 0xf0a33a)
        fault = pick(0xb82a36, 0xf78a91, 0xb42a20, 0xff8178)
        good = pick(0x226a3d, 0x78d694, 0x0f6a3c, 0x4cc38a)
        fill = (dark ? Color.white : .black).opacity(dark ? 0.09 : 0.06)
        track = (dark ? Color.white : .black).opacity(dark ? 0.14 : 0.12)
    }

    func of(_ mood: LiveCardState.Mood) -> Color {
        switch mood {
        case .works: accent
        case .needs: need
        case .ended: good
        case .stopped: fault
        case .lost: soft
        }
    }
}

/// Where the card is. The Lock Screen shows what the person allows it to show, and
/// the Dynamic Island is there only while the device is unlocked.
struct LiveCardPlace {
    let colors: LiveCardColors
    let card: LiveCardState
    let old: Bool
    let full: Bool
    /// The large Dynamic Island has less room.
    var island = false

    func mood(_ a: LiveCardState.Agent) -> LiveCardState.Mood { old && a.state != .ended && a.state != .stopped ? .lost : a.state }
    func color(_ a: LiveCardState.Agent) -> Color { colors.of(mood(a)) }
    var others: Int { max(0, card.agents.count - 1) + card.more }

    func sign(_ a: LiveCardState.Agent) -> String {
        switch mood(a) {
        case .needs: return "exclamationmark"
        case .ended: return "checkmark"
        case .stopped: return "xmark"
        case .lost: return "wifi.slash"
        case .works: break
        }
        return sign(full ? a.step?.kind : nil)
    }

    func sign(_ kind: String?) -> String {
        switch kind {
        case "edit": return "pencil"
        case "read": return "doc.text"
        case "search": return "magnifyingglass"
        case "think": return "ellipsis"
        default: return "terminal"
        }
    }

    func does(_ a: LiveCardState.Agent) -> String {
        if let note = note(a) { return note }
        switch a.state {
        case .needs: return asks(a)
        case .ended:
            if full, let c = a.changes, c.files > 0 { return files(c) }
            return "Done"
        case .stopped: return "Stopped with an error"
        case .lost: return "Not connected"
        case .works: return full ? a.step?.line ?? "At work" : "At work"
        }
    }

    func asks(_ a: LiveCardState.Agent) -> String {
        if full, let words = a.ask?.words, !words.isEmpty { return words }
        let short = kind(a)
        return short.prefix(1).uppercased() + short.dropFirst()
    }

    /// What kind of question it is, to follow the name of the agent.
    func kind(_ a: LiveCardState.Agent) -> String {
        guard let short = a.ask?.short, !short.isEmpty else { return "needs you" }
        return short
    }

    /// What came of an answer, while the agent works on.
    func note(_ a: LiveCardState.Agent) -> String? {
        guard a.state != .needs, let note = a.ask?.note, !note.isEmpty else { return nil }
        return note
    }

    func rest(_ a: LiveCardState.Agent) -> String { a.state == .lost ? "not connected" : others > 0 ? also : a.place }

    /// The agents that the card does not draw.
    var also: String { card.side.isEmpty ? "and \(others) more" : card.side.prefix(1).lowercased() + card.side.dropFirst() }

    func files(_ c: LiveCardState.Changes) -> String { c.files == 1 ? "1 file changed" : "\(c.files) files changed" }
}

/// How long the state lasts, or when the card was last right. iOS stops the app
/// soon after it leaves the screen, and the card stays. A timer has no width of its
/// own: without one, the Lock Screen draws an empty card. On a dimmed screen iOS
/// rounds a timer, and says "5 minutes" after 25 seconds, so the card says there
/// when the state began.
struct LiveCardTime: View {
    @Environment(\.isLuminanceReduced) private var dimmed
    @ScaledMetric(relativeTo: .subheadline) private var width = 72
    let place: LiveCardPlace
    let agent: LiveCardState.Agent
    var edge = Alignment.trailing

    var body: some View {
        Group {
            if agent.state == .ended || agent.state == .stopped {
                if let since = agent.since { Text(since.formatted(date: .omitted, time: .shortened)) }
            } else if place.old {
                Text("As of \(place.card.at.formatted(date: .omitted, time: .shortened))")
            } else if let since = agent.since, agent.state != .lost {
                if dimmed {
                    Text("Since \(since.formatted(date: .omitted, time: .shortened))")
                } else {
                    Text(since, style: .timer).multilineTextAlignment(edge == .leading ? .leading : .trailing).frame(width: width, alignment: edge)
                }
            }
        }
        .monospacedDigit().lineLimit(1).fixedSize()
        .foregroundStyle(agent.state == .needs && !place.old ? place.color(agent) : place.colors.soft)
    }
}

/// The sign of an agent in a ring. The ring is there only for a plan, and full when
/// the work is done.
struct LiveCardRing: View {
    let place: LiveCardPlace
    let agent: LiveCardState.Agent
    var size: CGFloat = 46, width: CGFloat = 4

    var body: some View {
        let color = place.color(agent)
        ZStack {
            if let part {
                Circle().stroke(place.colors.track, lineWidth: width)
                Circle().trim(from: 0, to: part).stroke(color, style: StrokeStyle(lineWidth: width, lineCap: .round)).rotationEffect(.degrees(-90))
            } else {
                Circle().fill(color.opacity(0.16)).padding(-width / 2)
            }
            Image(systemName: place.sign(agent)).font(.system(size: size * 0.38, weight: .semibold)).foregroundStyle(color)
        }
        .padding(width / 2).frame(width: size, height: size).accessibilityHidden(true)
    }

    private var part: CGFloat? {
        if agent.state == .ended { return 1 }
        guard let p = agent.plan else { return nil }
        return max(0.02, CGFloat(p.done) / CGFloat(p.total))
    }
}

struct LiveCardTilly: View {
    let place: LiveCardPlace
    let agent: LiveCardState.Agent
    var size: CGFloat = 58

    var body: some View {
        let color = place.color(agent)
        RoundedRectangle(cornerRadius: size * 0.28).fill(color.opacity(0.16)).frame(width: size, height: size)
            .overlay { LiveCardFace().padding(size * 0.1) }
            .overlay(alignment: .bottomTrailing) {
                Image(systemName: place.sign(agent)).font(.system(size: 10, weight: .bold)).foregroundStyle(place.colors.ink)
                    .frame(width: 20, height: 20).background(color, in: .circle)
                    .overlay { Circle().stroke(place.colors.ground, lineWidth: 2).padding(-1) }.offset(x: 4, y: 4)
            }
            .accessibilityHidden(true)
    }
}

struct LiveCardFace: View {
    var body: some View { Image(uiImage: Self.picture).resizable().scaledToFit() }

    private static let picture = Bundle.main.path(forResource: "tilly", ofType: "png").flatMap { UIImage(contentsOfFile: $0) } ?? UIImage()
}

/// The steps of a plan. More than ten parts are too small to count, so they are one
/// bar.
struct LiveCardBar: View {
    let place: LiveCardPlace
    let plan: LiveCardState.Plan

    var body: some View {
        let color = place.old || place.card.mood == .lost ? place.colors.soft : place.colors.accent
        Group {
            if plan.total <= 10 {
                HStack(spacing: 4) {
                    ForEach(0..<plan.total, id: \.self) { i in
                        Capsule().fill(i < plan.done ? color : i == plan.at - 1 ? color.opacity(0.55) : place.colors.track)
                    }
                }
            } else {
                GeometryReader { room in
                    Capsule().fill(place.colors.track)
                    Capsule().fill(color).frame(width: room.size.width * CGFloat(plan.done) / CGFloat(plan.total))
                }
            }
        }
        .frame(height: 6).accessibilityHidden(true)
    }
}

struct LiveCardChanges: View {
    let place: LiveCardPlace
    let changes: LiveCardState.Changes

    var body: some View {
        HStack(spacing: 5) {
            Text("+\(changes.added)").foregroundStyle(place.colors.good)
            Text("\u{2212}\(changes.removed)").foregroundStyle(place.colors.fault)
        }
        .fontWeight(.semibold).monospacedDigit().lineLimit(1).fixedSize()
        .accessibilityElement().accessibilityLabel("\(changes.added) lines added, \(changes.removed) removed")
    }
}

/// A command stands whole on the card or not at all, because the buttons under it
/// answer for the whole of it.
struct LiveCardCommand: View {
    let place: LiveCardPlace
    let ask: LiveCardState.Ask
    var tight = false

    var body: some View {
        let first = ask.command.prefix { !$0.isWhitespace }
        (ask.shell ? Text("$ ").foregroundStyle(place.colors.faint) + Text(first).foregroundStyle(place.colors.code) + Text(ask.command.dropFirst(first.count)) : Text(ask.command))
            .font(.footnote.monospaced()).foregroundStyle(place.colors.text)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 10).padding(.vertical, place.island || tight ? 4 : 6).frame(maxWidth: .infinity, alignment: .leading)
            .background(place.colors.fill, in: .rect(cornerRadius: 9))
    }
}

/// The answers. shown is false where the card does not show the whole request: then
/// the place of Allow says where to read it.
struct LiveCardButtons: View {
    let place: LiveCardPlace
    let ask: LiveCardState.Ask
    let shown: Bool
    private var height: CGFloat { place.island ? 30 : 34 }

    var body: some View {
        if !ask.note.isEmpty {
            Text(ask.note).font(.subheadline.weight(.semibold)).foregroundStyle(place.colors.soft).frame(maxWidth: .infinity, minHeight: height)
        } else if !place.old, deny || allow {
            HStack(spacing: 8) {
                if deny { button("Reject", "deny", place.colors.text, place.colors.track) }
                if allow {
                    button("Allow once", "allow", place.colors.ink, place.colors.accent)
                } else {
                    hint(shown && place.full ? "Allow it in tuios" : "Read it in tuios")
                }
            }
        } else {
            hint("Open tuios to answer")
        }
    }

    private func hint(_ words: String) -> some View {
        Text(words).font(.footnote).foregroundStyle(place.colors.soft).lineLimit(1).minimumScaleFactor(0.7).frame(maxWidth: .infinity, minHeight: height)
    }

    private var deny: Bool { ask.may.contains("deny") && !ask.id.isEmpty }
    private var allow: Bool { shown && place.full && !ask.risky && ask.may.contains("allow") && !ask.id.isEmpty }

    private func button(_ words: String, _ action: String, _ ink: Color, _ ground: Color) -> some View {
        LiveCardPress(id: ask.id, action: action) {
            Text(words).font(.subheadline.weight(.semibold)).foregroundStyle(ink).lineLimit(1).minimumScaleFactor(0.7)
                .padding(.horizontal, 8).frame(maxWidth: .infinity, minHeight: height).background(ground, in: .capsule)
        }
    }
}

/// The card, without its padding. Each look has versions from the roomy one to the
/// short one, and the first that fits is drawn: a large text size drops the footer
/// first, then the step. Only a version that shows the whole command has Allow.
struct LiveCardBody: View {
    @Environment(\.dynamicTypeSize) private var size
    let place: LiveCardPlace
    var head = true

    var body: some View { LiveCardRoom { look } }

    @ViewBuilder private var look: some View {
        if size.isAccessibilitySize, let a = place.card.agents.first {
            big(a)
        } else if place.card.look != .list, let a = place.card.agents.first {
            one(a)
        } else if place.card.agents.isEmpty {
            plain
        } else {
            list
        }
    }

    /// The largest text sizes leave room for three lines: who, what, and the answers
    /// or the time.
    private func big(_ a: LiveCardState.Agent) -> some View {
        ViewThatFits(in: .vertical) {
            if a.state == .needs {
                stack(4) { line(name(a)); command(a); buttons(a, true) }
                stack(4) { line(name(a)); buttons(a, a.ask?.command.isEmpty ?? true) }
            } else if place.card.look == .list, place.others > 0 {
                stack(2) { line(place.card.title); line(a.name + ": " + place.does(a)); time(a) }
                stack(2) { line(place.card.title); time(a) }
            } else {
                stack(2) { line(name(a)); Text(place.does(a)).font(.callout).foregroundStyle(place.colors.text).lineLimit(2).minimumScaleFactor(0.7); time(a) }
                stack(2) { line(name(a)); Text(place.does(a)).font(.callout).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.6); time(a) }
                stack(2) { line(name(a)); time(a) }
            }
            line(name(a))
        }
    }

    private func line(_ words: String) -> some View {
        Text(words).font(.headline).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.55).frame(maxWidth: .infinity, alignment: .leading)
    }

    private func time(_ a: LiveCardState.Agent) -> some View { LiveCardTime(place: place, agent: a, edge: .leading).font(.footnote) }

    private var plain: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(place.card.title).font(.headline).foregroundStyle(place.colors.text)
            Text(place.full ? place.card.body : place.card.short).font(.footnote).foregroundStyle(place.colors.soft)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func one(_ a: LiveCardState.Agent) -> some View {
        ViewThatFits(in: .vertical) {
            if a.state == .needs {
                version(a, spacing: 10) { command(a); buttons(a, true) }
                version(a, spacing: place.island ? 4 : 6, small: true) { command(a, tight: true); buttons(a, true) }
                if head { stack(4) { brief(a); command(a, tight: true); buttons(a, true) } }
                version(a, spacing: 6, small: true) { buttons(a, false) }
            } else {
                version(a, spacing: 10) { middle(a, 3); bar(a); foot(a) }
                version(a, spacing: 8) { middle(a, 2); bar(a); foot(a) }
                version(a, spacing: 6, small: true) { middle(a, 2); bar(a) }
                version(a, spacing: 6, small: true) { middle(a, 1) }
            }
            version(a, spacing: 0, small: true) { EmptyView() }
        }
    }

    private func version(_ a: LiveCardState.Agent, spacing: CGFloat, small: Bool = false, @ViewBuilder _ rest: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: spacing) {
            if place.card.look == .tilly { said(a, small) } else { top(a, small) }
            rest()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func top(_ a: LiveCardState.Agent, _ small: Bool) -> some View {
        if head {
            crown(a, small)
        } else if a.state == .needs {
            Text(place.asks(a)).font(.subheadline.weight(.semibold)).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.7)
        }
    }

    private func crown(_ a: LiveCardState.Agent, _ small: Bool) -> some View {
        HStack(alignment: .top, spacing: 12) {
            LiveCardRing(place: place, agent: a, size: small ? 34 : 46)
            VStack(alignment: .leading, spacing: 1) {
                Text(name(a)).font(.headline).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.8)
                Text(under(a)).font(.footnote).foregroundStyle(place.colors.soft).lineLimit(1).minimumScaleFactor(0.8)
            }
            .frame(minHeight: small ? 34 : 46).frame(maxWidth: .infinity, alignment: .leading)
            VStack(alignment: .trailing, spacing: 3) {
                LiveCardTime(place: place, agent: a).font(.subheadline)
                if a.state == .needs, place.others > 0 { Text("\(place.others) more").font(.footnote).foregroundStyle(place.colors.soft) }
            }
        }
    }

    private func said(_ a: LiveCardState.Agent, _ small: Bool) -> some View {
        HStack(alignment: .top, spacing: 14) {
            if head { LiveCardTilly(place: place, agent: a, size: small || a.state == .needs ? 48 : 58) }
            VStack(alignment: .leading, spacing: 1) {
                if head {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        (Text(a.name).foregroundStyle(place.colors.soft) + Text((place.others > 0 || a.state == .lost ? ", " : " ") + place.rest(a)).foregroundStyle(place.colors.faint))
                            .font(.footnote).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                        LiveCardTime(place: place, agent: a).font(.footnote)
                    }
                }
                Text(words(a)).font(.callout.weight(.semibold)).foregroundStyle(place.colors.text)
                    .lineLimit(small ? 2 : 3).fixedSize(horizontal: false, vertical: true).contentTransition(.opacity)
            }
        }
    }

    private func name(_ a: LiveCardState.Agent) -> String {
        switch a.state {
        case .needs: a.name + " asks"
        case .ended: a.name + " is done"
        case .stopped: a.name + " stopped"
        case .works, .lost: a.name
        }
    }

    private func under(_ a: LiveCardState.Agent) -> String {
        if a.state == .needs { return place.asks(a) }
        if a.state == .lost { return a.place + ", not connected" }
        var out = a.place
        if let took = a.took { out += ", after " + length(took) }
        return out + (place.others > 0 ? ", " + place.also : "")
    }

    private func words(_ a: LiveCardState.Agent) -> String {
        if a.state != .needs, place.note(a) == nil, place.full, !a.say.isEmpty { return a.say }
        return place.does(a)
    }

    private func length(_ t: TimeInterval) -> String {
        let minutes = Int(t / 60)
        return minutes < 1 ? "\(max(1, Int(t))) s" : minutes < 60 ? "\(minutes) min" : "\(minutes / 60) h \(minutes % 60) min"
    }

    @ViewBuilder private func middle(_ a: LiveCardState.Agent, _ lines: Int) -> some View {
        if place.card.look != .tilly, let note = place.note(a) {
            Text(note).font(.callout.weight(.semibold)).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.7).contentTransition(.opacity)
        } else if place.card.look != .tilly, a.state == .works, !place.full && a.plan == nil || place.full && a.step == nil {
            Text(place.does(a)).font(.callout).foregroundStyle(place.colors.text)
        } else if place.card.look != .tilly, place.full {
            if a.state == .works || a.state == .lost {
                if let step = a.step {
                line(step).font(.callout).foregroundStyle(place.colors.text).lineLimit(1).contentTransition(.opacity)
                }
            } else if !a.say.isEmpty {
                Text(a.say).font(.subheadline).foregroundStyle(place.colors.text).lineLimit(lines).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func line(_ step: LiveCardState.Step) -> Text {
        step.word.isEmpty || step.text.isEmpty ? Text(step.line) : Text(step.word).fontWeight(.semibold) + Text(" " + step.text)
    }

    @ViewBuilder private func bar(_ a: LiveCardState.Agent) -> some View {
        if place.card.look != .tilly, a.state == .works || a.state == .lost, let plan = a.plan { LiveCardBar(place: place, plan: plan) }
    }

    @ViewBuilder private func foot(_ a: LiveCardState.Agent) -> some View {
        let changes = place.full ? a.changes : nil
        let pill = place.card.look == .tilly && place.full && a.state == .works && !a.say.isEmpty ? a.step.map { $0.kind == "other" || $0.text.isEmpty ? $0.line : $0.text } : nil
        let left = place.card.look == .tilly ? (a.state == .ended ? changes.map(place.files) : nil) : plan(a) ?? (a.state == .ended ? changes.map(place.files) : nil)
        if changes != nil || pill != nil || left != nil {
            HStack(spacing: 10) {
                if let pill {
                    Label(pill, systemImage: place.sign(a.step?.kind)).labelStyle(LiveCardPill(place: place, color: place.color(a)))
                }
                if let left { Text(left).lineLimit(1).contentTransition(.opacity) }
                Spacer(minLength: 0)
                if let changes, changes.added + changes.removed > 0 { LiveCardChanges(place: place, changes: changes) }
            }
            .font(.footnote).foregroundStyle(place.colors.soft)
        }
    }

    private func plan(_ a: LiveCardState.Agent) -> String? {
        guard a.state == .works || a.state == .lost, let p = a.plan else { return nil }
        if p.done >= p.total { return "All \(p.total) steps done" }
        if p.at == 0 { return "\(p.done) of \(p.total) steps done" }
        return "Step \(p.at) of \(p.total)" + (place.full && !p.now.isEmpty ? ", " + p.now : "")
    }

    @ViewBuilder private func command(_ a: LiveCardState.Agent, tight: Bool = false) -> some View {
        if place.full, let ask = a.ask, !ask.command.isEmpty { LiveCardCommand(place: place, ask: ask, tight: tight) }
    }

    private func brief(_ a: LiveCardState.Agent) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(name(a)).font(.subheadline.weight(.semibold)).foregroundStyle(place.colors.text).lineLimit(1).minimumScaleFactor(0.8).frame(maxWidth: .infinity, alignment: .leading)
            LiveCardTime(place: place, agent: a).font(.footnote)
        }
    }

    @ViewBuilder private func buttons(_ a: LiveCardState.Agent, _ shown: Bool) -> some View {
        if let ask = a.ask { LiveCardButtons(place: place, ask: ask, shown: shown) }
    }

    @ViewBuilder private var list: some View {
        let agents = place.card.agents
        let asks = agents.filter { $0.state == .needs }
        ViewThatFits(in: .vertical) {
            if asks.count == 1, let a = asks.first, a.ask != nil {
                stack(9) { title; asked(a); buttons(a, true); mini(agents.filter { $0 != a }) }
                stack(5) { title.padding(.bottom, 4); asked(a); buttons(a, true) }
                stack(place.island ? 4 : 6) { asked(a); buttons(a, true) }
                if !place.island { stack(4) { brief(a); command(a, tight: true); buttons(a, true) } }
                stack(6) { title; row(a); buttons(a, false) }
                stack(6) { row(a); buttons(a, false) }
            }
            if agents.count == 1 { stack(12) { title; alone(agents[0]) } }
            stack(9) { title; ForEach(agents, id: \.self) { row($0) } }
            stack(6) { ForEach(agents, id: \.self) { row($0) } }
            stack(4) { title; row(agents[0]) }
            title
        }
    }

    private func stack(_ spacing: CGFloat, @ViewBuilder _ rows: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: spacing, content: rows).frame(maxWidth: .infinity, alignment: .leading)
    }

    private var title: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(place.card.title).font(.headline).foregroundStyle(place.card.mood == .needs ? place.colors.of(.needs) : place.colors.text)
                .lineLimit(1).minimumScaleFactor(0.8).layoutPriority(1)
            Spacer(minLength: 0)
            Text(place.old ? "As of \(place.card.at.formatted(date: .omitted, time: .shortened))" : place.card.side)
                .font(.footnote).foregroundStyle(place.colors.soft).lineLimit(1)
        }
    }

    private func asked(_ a: LiveCardState.Agent) -> some View {
        ViewThatFits(in: .horizontal) {
            row(a, place.full ? a.ask?.command : nil, whole: true)
            VStack(alignment: .leading, spacing: place.island ? 4 : 5) {
                if place.island {
                    (Text(a.name).fontWeight(.semibold) + Text(" " + place.kind(a)).foregroundStyle(place.colors.soft))
                        .font(.subheadline).foregroundStyle(place.colors.text).lineLimit(1)
                } else {
                    row(a)
                }
                command(a)
            }
        }
    }

    private func alone(_ a: LiveCardState.Agent) -> some View {
        let color = place.color(a)
        return HStack(spacing: 11) {
            Image(systemName: place.sign(a)).font(.system(size: 16, weight: .bold)).foregroundStyle(color)
                .frame(width: 38, height: 38).background(color.opacity(0.16), in: .rect(cornerRadius: 11)).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(a.name).font(.subheadline.weight(.semibold)).foregroundStyle(place.colors.text)
                Text(place.does(a)).font(.subheadline).foregroundStyle(place.colors.soft).contentTransition(.opacity)
            }
            .lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
            if !place.old { LiveCardTime(place: place, agent: a).font(.subheadline) }
        }
    }

    private func row(_ a: LiveCardState.Agent, _ words: String? = nil, whole: Bool = false) -> some View {
        let color = place.color(a)
        return HStack(spacing: 9) {
            Image(systemName: place.sign(a)).font(.system(size: 11, weight: .bold)).foregroundStyle(color)
                .frame(width: 23, height: 23).background(color.opacity(0.16), in: .rect(cornerRadius: 7)).accessibilityHidden(true)
            Text(a.name).font(.subheadline.weight(.semibold)).foregroundStyle(place.colors.text).lineLimit(1).layoutPriority(1)
            Text(words ?? (a.state == .needs && a.ask?.command.isEmpty == false ? place.kind(a) : place.does(a)))
                .font(.subheadline).foregroundStyle(place.colors.soft).lineLimit(1).fixedSize(horizontal: whole, vertical: false)
                .frame(maxWidth: .infinity, alignment: .leading).contentTransition(.opacity)
            if !place.old { LiveCardTime(place: place, agent: a).font(.footnote) }
        }
    }

    @ViewBuilder private func mini(_ rest: [LiveCardState.Agent]) -> some View {
        if !rest.isEmpty {
            Text(rest.map { $0.name + ": " + place.does($0) }.joined(separator: ". ")).font(.caption).foregroundStyle(place.colors.faint).lineLimit(1)
        }
    }
}

/// Asks for one point more than its content. iOS gives the card the height it asks
/// for, rounded, and a version of that very height would not fit any more.
struct LiveCardRoom: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        var size = subviews.first?.sizeThatFits(proposal) ?? .zero
        if proposal.height == nil { size.height += 1 }
        return size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(bounds.size))
    }
}

struct LiveCardPill: LabelStyle {
    let place: LiveCardPlace
    let color: Color

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 5) {
            configuration.icon.font(.system(size: 10, weight: .bold)).foregroundStyle(color)
            configuration.title.foregroundStyle(place.colors.text).lineLimit(1)
        }
        .padding(.horizontal, 8).padding(.vertical, 3).background(place.colors.fill, in: .rect(cornerRadius: 8))
    }
}

/// The card on the Lock Screen. iOS gives it at most 160 points.
struct LiveCardView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var still
    let card: LiveCardState
    let old: Bool

    var body: some View {
        LiveCardBody(place: LiveCardPlace(colors: LiveCardColors(scheme, grey: card.grey), card: card, old: old, full: card.full))
            .dynamicTypeSize(...DynamicTypeSize.accessibility2)
            .padding(16)
            .animation(still ? nil : .smooth(duration: 0.35), value: card)
    }
}
