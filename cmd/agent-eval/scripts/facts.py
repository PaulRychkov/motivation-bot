import json
import os
import re
import sqlite3
import sys
from collections import Counter, defaultdict
from datetime import datetime, timedelta, timezone

world, target = sys.argv[1], sys.argv[2]
with open(os.path.join(world, "meta.json"), encoding="utf-8-sig") as f:
    meta = json.load(f)
local = timezone(timedelta(hours=5))
cutoff = datetime.strptime(meta["cutoff"], "%Y-%m-%d %H:%M").replace(tzinfo=local)
today = cutoff.date()
out = []


def open_db(name):
    db = sqlite3.connect("file:%s?mode=ro" % os.path.join(world, name).replace("\\", "/"), uri=True)
    db.row_factory = sqlite3.Row
    db.text_factory = lambda b: b.decode("utf-8", "replace")
    return db


bot, tasks, pomo = open_db("bot.db"), open_db("tasks.db"), open_db("pomodoro.db")


def q(db, sql, *args):
    return [dict(r) for r in db.execute(sql, args)]


def moment(value):
    if not value:
        return None
    m = re.match(r"(\d{4}-\d\d-\d\d)[T ](\d\d:\d\d)(:\d\d)?(\.\d+)?\s*(Z|[+-]\d\d:?\d\d)?", str(value))
    if not m:
        return None
    zone = m.group(5)
    tz = timezone.utc
    if zone and zone != "Z":
        digits = zone[1:].replace(":", "")
        delta = timedelta(hours=int(digits[:2]), minutes=int(digits[2:]))
        tz = timezone(delta if zone[0] == "+" else -delta)
    parsed = datetime.strptime(m.group(1) + " " + m.group(2) + (m.group(3) or ":00"), "%Y-%m-%d %H:%M:%S")
    return parsed.replace(tzinfo=tz).astimezone(local)


def day(value):
    return moment(value).date().isoformat() if moment(value) else str(value)[:10]


def clock(value):
    return moment(value).strftime("%H:%M") if moment(value) else "?"


def stamp(value):
    return moment(value).strftime("%d.%m %H:%M") if moment(value) else "?"


def data(value):
    if isinstance(value, (bytes, bytearray)):
        value = value.decode("utf-8", "replace")
    if isinstance(value, str):
        try:
            return json.loads(value)
        except ValueError:
            return value
    return value


def short(value, limit=600):
    text = value if isinstance(value, str) else json.dumps(value, ensure_ascii=False)
    text = " ".join(text.split())
    return text if len(text) <= limit else text[:limit] + "…"


def since(days):
    return (today - timedelta(days=days)).isoformat()


def head(title):
    out.append("\n## " + title + "\n")


def line(text):
    out.append(text)


def minutes(seconds):
    total = int(round(seconds / 60))
    return "%d ч %02d мин" % divmod(total, 60) if total >= 60 else "%d мин" % total


line("# Что есть в снимке")
line("")
line("Данные обрезаны на %s (%s). Все времена ниже в этом поясе. Телефонные события заканчиваются раньше, если телефон молчал." % (meta["cutoff"], meta["zone"]))
line("Базы снимка: bot.db (бот), tasks.db («Задачи»), pomodoro.db (помидор). Чего здесь нет, того бот из этих баз узнать не мог.")

head("Профиль и настройки")
for p in q(bot, "select * from chat_profiles"):
    line("- профиль бота: " + ", ".join("%s=%s" % (k, v) for k, v in p.items() if v not in (None, "") and k not in ("id", "created_at", "updated_at")))
for r in q(tasks, "select data from records where kind='profile'"):
    line("- профиль тела: " + short(data(r["data"])))
for s in q(pomo, "select * from settings"):
    line("- помидор: фокус %d мин, перерывы %d/%d мин, блоки дня %s (всего %d), день %02d:%02d–%02d:%02d, доля окна %s%%" % (
        s["focus_duration_seconds"] // 60, s["short_break_seconds"] // 60, s["long_break_seconds"] // 60, s["day_blocks"],
        sum(data(s["day_blocks"]) or []), s["day_start_minutes"] // 60, s["day_start_minutes"] % 60,
        s["day_end_minutes"] // 60, s["day_end_minutes"] % 60, s["window_share_percent"]))
for p in q(pomo, "select name, slots from presets"):
    line("- пресет «%s»: %d помидоров" % (p["name"], len(data(p["slots"]) or [])))

head("Заметки бота о пользователе")
for n in q(bot, "select key, value, expires_at, updated_at from agent_notes order by key"):
    if n["key"].startswith(("offline_sync", "phone_coverage:999")):
        continue
    line("- %s (обновлено %s): %s" % (n["key"], stamp(n["updated_at"]), short(data(n["value"]))))

head("Цели и вес")
for r in q(tasks, "select kind, date, data from records where kind in ('goal','body') order by kind, date"):
    line("- %s %s: %s" % ("цель" if r["kind"] == "goal" else "замер тела", r["date"], short(data(r["data"]), 1500)))

head("Программа тренировок")
for r in q(tasks, "select data from records where kind='program'"):
    program = data(r["data"])
    for i, d in enumerate(program.get("days", []), 1):
        parts = []
        for g in d.get("groups", []):
            names = ", ".join(e.get("name", "") for e in g.get("exercises") or [])
            parts.append("%s %s подх.%s" % (g.get("name"), g.get("sets"), " (" + names + ")" if names else ""))
        line("- %s: %s" % (d.get("title") or "День %d" % i, "; ".join(parts)))
    rest = {k: v for k, v in program.items() if k != "days"}
    if rest:
        line("- прочее в программе: " + short(rest))

head("Тренировки")
line("Записи в «Задачах»:")
for r in q(tasks, "select date, at, data from records where kind='workout' order by date desc, at desc"):
    w = data(r["data"])
    groups = []
    for g in w.get("groups") or []:
        names = []
        for e in g.get("exercises") or []:
            extra = {k: v for k, v in e.items() if k != "name" and v not in (None, "", [], 0)}
            names.append(e.get("name", "") + (" " + short(extra, 120) if extra else ""))
        groups.append("%s %s%s" % (g.get("name"), g.get("sets"), " (" + ", ".join(names) + ")" if names else ""))
    when = "%s–%s" % (clock(w.get("started_at")), clock(w.get("ended_at"))) if w.get("started_at") else "время не записано"
    line("- %s %s «%s», %s, источник %s: %s%s" % (
        r["date"], when, w.get("title"), w.get("status"), w.get("source") or "не указан",
        "; ".join(groups) or "групп нет", ". Заметка: " + w["note"] if w.get("note") else ""))
line("")
line("Тренировки, присланные телефоном (часы, Mi Fitness):")
for e in q(bot, "select occurred_at, created_at, detail from device_events where kind='workout' order by julianday(occurred_at) desc"):
    d = data(e["detail"]) or {}
    line("- %s %s–%s, %s, %s; получено ботом %s" % (day(e["occurred_at"]), clock(e["occurred_at"]), clock(d.get("end")), d.get("exercise"), minutes(d.get("duration_ms", 0) / 1000), stamp(e["created_at"])))

head("Питание")
line("Записи в «Задачах» по дням (ккал, белки, жиры, углеводы в граммах):")
meals = defaultdict(list)
for r in q(tasks, "select id, date, at, data from records where kind='meal' order by date, at"):
    meals[r["date"]].append(r)
for date in sorted(meals, reverse=True):
    total = Counter()
    rows = []
    for r in meals[date]:
        m = data(r["data"])
        items = []
        for it in m.get("items") or []:
            n = it.get("nutrients") or {}
            for k in ("kcal", "protein", "fat", "carbs"):
                total[k] += n.get(k) or 0
            items.append("%s %s г = %d ккал, Б %.0f, Ж %.0f, У %.0f (основание: %s)" % (
                it.get("name"), round(it.get("grams") or 0), round(n.get("kcal") or 0), n.get("protein") or 0, n.get("fat") or 0, n.get("carbs") or 0, short(it.get("basis") or "", 160)))
        rows.append("  - %s %s: %s" % (clock(r["at"]) if r["at"] else "?", m.get("kind") or "", "; ".join(items)))
    line("- %s: итого %d ккал, Б %.0f, Ж %.0f, У %.0f" % (date, total["kcal"], total["protein"], total["fat"], total["carbs"]))
    out.extend(rows)
line("")
line("Оценки калорий, которые бот держит о записях еды (первая, текущая, границы):")
for e in q(bot, "select date, title, first_kcal, current_kcal, lower_kcal, upper_kcal, revised, closed from meal_estimates order by date desc, recorded_at desc"):
    bounds = ", от %.0f до %.0f" % (e["lower_kcal"], e["upper_kcal"]) if e["upper_kcal"] else ""
    line("- %s «%s»: первая %.0f, сейчас %.0f%s%s" % (
        e["date"], e["title"], e["first_kcal"] or 0, e["current_kcal"] or 0, bounds, ", пересматривалась" if e["revised"] else ""))

head("Сон")
line("У случая с полем at бот видит только то, что телефон успел прислать к этому моменту (время получения указано).")
for e in q(bot, "select occurred_at, created_at, detail from device_events where kind='sleep' order by julianday(occurred_at) desc"):
    d = data(e["detail"]) or {}
    start, end = moment(e["occurred_at"]), moment(d.get("end"))
    stages = Counter()
    for s in d.get("stages") or []:
        stages[s.get("stage")] += (moment(s.get("end")) - moment(s.get("start"))).total_seconds()
    line("- ночь на %s: лёг %s, встал %s, в постели %s; %s; получено ботом %s" % (
        end.date().isoformat() if end else "?", stamp(e["occurred_at"]), stamp(d.get("end")),
        minutes((end - start).total_seconds()) if end else "?", ", ".join("%s %s" % (k, minutes(v)) for k, v in sorted(stages.items())), stamp(e["created_at"])))
line("")
line("Начало дня по боту: " + "; ".join("%s с %s (%s)" % (r["date"], clock(r["starts_at"]), r["source"]) for r in q(bot, "select date, starts_at, source from day_starts order by date desc limit 14")))

head("Задачи и расписание")
topics = {t["id"]: t["name"] for t in q(tasks, "select id, name from topics")}
rules = q(tasks, "select * from tasks order by topic_id, title")
names = {t["id"]: t["title"] for t in rules}
line("Правила задач:")
for t in rules:
    at = "%02d:%02d" % divmod(t["start_time_minutes"], 60) if t["start_time_minutes"] is not None else "без времени"
    line("- «%s» (%s): %s %s, %s%s, тип %s%s%s%s" % (
        t["title"], topics.get(t["topic_id"], "без темы"), t["recurrence_kind"], t["recurrence_params"] or "", at,
        " на %d мин" % t["estimated_duration_minutes"] if t["estimated_duration_minutes"] else "",
        t["activity_kind"], "" if t["is_active"] else ", выключена", ", с %s" % t["start_date"] if t["start_date"] else "",
        ", дедлайн %s" % t["due"] if t["due"] else ""))
line("")
line("Дни задач (выполнено и не выполнено), 14 дней назад и 7 вперёд:")
by_date = defaultdict(list)
for o in q(tasks, "select * from task_occurrences where date>=? and date<=? order by date", since(14), (today + timedelta(days=7)).isoformat()):
    by_date[o["date"]].append(o)
for date in sorted(by_date):
    groups = defaultdict(list)
    for o in by_date[date]:
        title = names.get(o["task_id"], "?")
        if o["progress_minutes"]:
            title += " (%d мин)" % o["progress_minutes"]
        groups[o["status"]].append(title)
    line("- %s: %s" % (date, "; ".join("%s: %s" % (k, short(", ".join(v), 700)) for k, v in sorted(groups.items()))))
overdue = q(tasks, "select count(*) n from task_occurrences where status in ('pending','missed') and date<?", today.isoformat())
line("- невыполненных дней задач до сегодня всего: %d" % overdue[0]["n"])

head("Помидоры")
sessions = q(pomo, "select * from sessions where julianday(started_at)>=julianday(?) order by julianday(started_at)", since(30))
days = defaultdict(list)
for s in sessions:
    days[day(s["started_at"])].append(s)


def focus_seconds(s):
    if s["focus_seconds"] is not None:
        return s["focus_seconds"]
    end = moment(s["ended_at"]) or (moment(s["paused_at"]) if s["paused_at"] else cutoff)
    return max(0, (end - moment(s["started_at"])).total_seconds() - (s["paused_total_seconds"] or 0))


line("По дням за 30 дней (фокус-сессии; долями считаются досрочно прерванные):")
for date in sorted(days, reverse=True):
    focus = [s for s in days[date] if s["kind"] == "focus"]
    titles = Counter(s["task_title_snapshot"] or s["label"] or "без названия" for s in focus)
    line("- %s: сессий %d, завершённых %d, зачтено помидоров %.2f, фокус %s; %s" % (
        date, len(focus), sum(1 for s in focus if s["outcome"] == "completed"), sum(s["credit_twelfths"] or 0 for s in focus) / 12,
        minutes(sum(focus_seconds(s) for s in focus)), ", ".join("%s ×%d" % kv for kv in titles.most_common())))
line("")
line("Каждая сессия за последние 4 дня:")
for date in sorted(days, reverse=True)[:4]:
    for s in days[date]:
        line("- %s %s–%s %s «%s»: %s, фокус %s%s" % (
            date, clock(s["started_at"]), clock(s["ended_at"]) if s["ended_at"] else "идёт",
            "фокус" if s["kind"] == "focus" else "перерыв", s["task_title_snapshot"] or s["label"] or "", s["outcome"] or ("на паузе" if s["paused_at"] else "не окончена"),
            minutes(focus_seconds(s)) if s["kind"] == "focus" else "—", ", на паузе с " + clock(s["paused_at"]) if s["paused_at"] and not s["ended_at"] else ""))
line("")
line("План помидоров на %s:" % today.isoformat())
for p in q(pomo, "select * from plan_slots where date=? order by idx", today.isoformat()):
    line("- слот %d: %s%s" % (p["idx"] + 1, p["task_title"] or p["label"] or "пусто", ", с %02d:%02d" % divmod(p["start_minutes"], 60) if p["start_minutes"] is not None else ""))

head("Ноутбук по дням (помидор следит за активностью)")
segments = q(pomo, "select * from activity_segments where julianday(started_at)>=julianday(?) order by julianday(started_at)", since(14))
grouped = defaultdict(list)
for s in segments:
    start, end = moment(s["started_at"]), moment(s["ended_at"]) or cutoff
    while start and start < end:
        midnight = start.replace(hour=0, minute=0, second=0, microsecond=0) + timedelta(days=1)
        part = min(end, midnight)
        grouped[start.date().isoformat()].append(dict(s, started_at=start.isoformat(), ended_at=part.isoformat()))
        start = part
for date in sorted(grouped, reverse=True):
    kinds, activities, apps, offline = Counter(), Counter(), Counter(), []
    first, last = None, None
    for s in grouped[date]:
        spent = max(0, (moment(s["ended_at"]) - moment(s["started_at"])).total_seconds())
        if s["source"] != "laptop":
            offline.append("%s–%s %s %s %s" % (clock(s["started_at"]), clock(s["ended_at"]), s["source"].split(":")[0], s["category"], s["activity"] or s["title"]))
            continue
        kinds[s["kind"]] += spent
        if s["kind"] != "idle":
            first = first or s["started_at"]
            last = s["ended_at"]
            activities["%s / %s" % (s["category"], s["activity"] or s["topic"] or "без задачи")] += spent
            apps[s["app"] or "?"] += spent
    line("- %s: %s; %s; занятия: %s; программы: %s" % (
        date, "за ноутбуком с %s до %s" % (clock(first), clock(last)) if first else "за ноутбуком не работал", ", ".join("%s %s" % (k, minutes(v)) for k, v in kinds.most_common()),
        ", ".join("%s %s" % (k, minutes(v)) for k, v in activities.most_common(6)),
        ", ".join("%s %s" % (k, minutes(v)) for k, v in apps.most_common(6))))
    if offline:
        line("  - не за ноутбуком: " + "; ".join(offline))
line("")
line("Сайты по дням:")
visits = defaultdict(Counter)
for v in q(pomo, "select visited_at, domain, duration_seconds from browser_visits where julianday(visited_at)>=julianday(?)", since(14)):
    visits[day(v["visited_at"])][v["domain"]] += 1
for date in sorted(visits, reverse=True):
    line("- %s (посещений): %s" % (date, ", ".join("%s %d" % kv for kv in visits[date].most_common(10))))

head("Телефон по дням")
events = q(bot, "select kind, package, label, title, occurred_at from device_events where julianday(occurred_at)>=julianday(?) order by julianday(occurred_at)", since(14))
phone = defaultdict(list)
for e in events:
    phone[day(e["occurred_at"])].append(e)
for date in sorted(phone, reverse=True):
    apps, open_apps, screen, on, unlocks, media = Counter(), {}, 0, None, 0, []
    for e in phone[date]:
        at = moment(e["occurred_at"])
        if e["kind"] == "screen_on":
            on = on or at
        elif e["kind"] == "screen_off" and on:
            screen += (at - on).total_seconds()
            on = None
        elif e["kind"] == "unlocked":
            unlocks += 1
        elif e["kind"] == "app_resumed":
            open_apps[e["package"]] = (at, e["label"] or e["package"])
        elif e["kind"] in ("app_paused", "app_stopped") and e["package"] in open_apps:
            start, label = open_apps.pop(e["package"])
            apps[label] += min(3600, (at - start).total_seconds())
        elif e["kind"] == "media" and e["title"]:
            media.append(e["title"])
    line("- %s: экран %s, разблокировок %d, события %s–%s; программы: %s%s" % (
        date, minutes(screen), unlocks, clock(phone[date][0]["occurred_at"]), clock(phone[date][-1]["occurred_at"]),
        ", ".join("%s %s" % (k, minutes(v)) for k, v in apps.most_common(8)),
        "; смотрел: " + short("; ".join(dict.fromkeys(media)), 300) if media else ""))
last_phone = q(bot, "select max(occurred_at) at from device_events where kind not in ('sleep','workout')")[0]["at"]
line("- последнее событие телефона: %s" % stamp(last_phone))


def messages(where, *args):
    return q(bot, "select m.*, i.kind intervention_kind from dialog_messages m left join interventions i on i.id=m.intervention_id where " + where + " order by julianday(m.created_at)", *args)


def said(m, limit):
    buttons = data(m["buttons"]) if m.get("buttons") else None
    extra = " [кнопки: %s]" % ", ".join(b.get("text", "") for b in buttons) if isinstance(buttons, list) and buttons else ""
    mark = (" [удалено]" if m["deleted_at"] else "") + (" [исправлено]" if m["edited_at"] else "")
    photo = " [вложения]" if m.get("attachments") and data(m["attachments"]) else ""
    return "%s%s%s%s" % (short(m["content"] or "", limit), extra, photo, mark)


head("Напоминания и отчёты бота за 14 дней (писал сам, без вопроса)")
for m in messages("m.role='assistant' and (m.origin='background' or m.intervention_id is not null) and julianday(m.created_at)>=julianday(?)", since(14)):
    kind = m["intervention_kind"] or "фоновое"
    line("- %s [%s] %s" % (stamp(m["created_at"]), kind, said(m, 1500 if kind == "day_report" else 300)))

head("Переписка за 3 дня")
for m in messages("m.role in ('user','assistant') and julianday(m.created_at)>=julianday(?)", since(3)):
    if m["role"] == "assistant" and (m["origin"] == "background" or m["intervention_id"]):
        continue
    text = said(m, 900)
    if text:
        line("- %s %s: %s" % (stamp(m["created_at"]), "человек" if m["role"] == "user" else "бот", text))

with open(target, "w", encoding="utf-8", newline="\n") as f:
    f.write("\n".join(out) + "\n")
print(target, len(out), "lines", os.path.getsize(target), "bytes")
