# Sicherheit

## Eine Sicherheitslücke melden

Bitte melde eine Sicherheitslücke vertraulich über GitHub, nicht in einem Issue, einem Pull Request oder einer
Diskussion: https://github.com/camus-cms/camus/security/advisories/new (im Repository: *Security*, *Report a
vulnerability*). Die Meldung sehen nur du und die Maintainer.

Nenne uns, soweit du kannst:

* was betroffen ist: den Teil von Camus, die Version oder den Commit, die Konfiguration, die es braucht;
* wie es sich nachstellen lässt, so kurz es geht;
* was ein Angreifer damit gewinnt;
* ob und wann du es veröffentlichen willst.

## Was dann geschieht

Wir bestätigen die Meldung und halten dich darin auf dem Laufenden, während wir an einer Korrektur arbeiten. Wir
vereinbaren mit dir ihren Schweregrad, wie [das Bedrohungsmodell](docs/THREATS.de.md#schweregrade) ihn bemisst, und er
entscheidet, wie bald die Korrektur kommt. Das Advisory erscheint mit dem Release, das die Lücke schließt, und nennt
dich, es sei denn, du möchtest nicht genannt werden. Bitte behalte die Lücke bis dahin für dich.

## Versionen

Camus steht bei 0.x: Korrekturen kommen nur ins neueste Release und nach `main`. Aktualisiere auf das neueste Release.

## Was zählt

[Das Bedrohungsmodell](docs/THREATS.de.md) sagt, wer in Camus was darf und welche Grenzen Camus zwischen ihnen hält:
Eine Sicherheitslücke ist ein Weg an einer davon vorbei. Sie zählt in Camus, wie dieses Repository es hat: der Server
(`cmd/camus`), die Plugins in `cmd/`, die Themes und Erweiterungen, die Images und das Helm-Chart. Keine
Sicherheitslücke ist:

* **der Entwicklungsmodus** (`authz.dev_user` in der Konfiguration, wie in `configs/camus.yaml` und im Demo-Image):
  Jede Anfrage an den Redaktionsserver ist dieser Benutzer mit allen Rollen, mit Absicht. Er ist zum Ausprobieren auf
  dem eigenen Rechner; der Server startet in ihm nicht auf einer Adresse, die andere Rechner erreichen, es sei denn,
  `dev_allow_remote` erlaubt es.
* **eine Lücke einer Abhängigkeit**, die Camus nicht erreicht: Melde sie ihrem Projekt. Ist Camus betroffen und braucht
  eine eigene Korrektur, melde sie auch hier.
* **Erweiterungen und Themes eines anderen Katalogs**: Melde sie denen, die sie gemacht haben.
