# Wie Camus geführt wird

[English](GOVERNANCE.md) · **Deutsch**

Wer über Camus entscheidet, wie, und wie jemand dazu kommt, mitzuentscheiden. Wie man beiträgt, sagt
[CONTRIBUTING.de.md](CONTRIBUTING.de.md), wie man eine Sicherheitslücke meldet, [SECURITY.de.md](SECURITY.de.md).

## Rollen

* **Beitragende** sind alle, die ein Issue öffnen, einen Pull Request schicken, einen prüfen, übersetzen oder die Fragen
  anderer beantworten. Dafür muss niemand fragen.
* **Maintainer** prüfen und mergen Pull Requests, sortieren die Issues, kümmern sich um die Meldungen von
  Sicherheitslücken, machen die Releases und entscheiden über die Richtung von Camus. Es sind die Mitglieder des Teams
  *Maintainers* der Organisation `camus-cms` auf GitHub. Heute sind es die Leute der Clouds Sky GmbH, die Camus begonnen
  haben; die Clouds Sky GmbH hält das Urheberrecht an Camus (siehe [NOTICE](NOTICE)), jeder Beitragende das an seinen
  Beiträgen.

## Wie entschieden wird

Öffentlich, in den Issues und den Pull Requests auf GitHub; eine Sicherheitslücke vertraulich, bis ihre Korrektur
draußen ist (siehe [SECURITY.de.md](SECURITY.de.md)).

* **Eine Änderung** wird gemergt, sobald ein Maintainer, der sie nicht geschrieben hat, sie gutgeheißen hat und die
  Prüfungen der CI bestanden sind. Die Änderung eines Maintainers wartet auf das Review eines anderen Maintainers,
  sobald es zwei gibt.
* **Eine größere Änderung** (eine neue Abhängigkeit, eine Änderung am Protokoll der Plugins, an der API, am Format der
  Inhalte oder der Konfiguration, eine Funktion, die dem Kern eine Ansicht oder einen Seitentyp hinzufügt) beginnt als
  Issue und wird gebaut, sobald ein Maintainer dem Weg zugestimmt hat. Camus ist für viele Arten von Sites: Eine
  Funktion wird für sie entworfen, nicht um eine herum.
* **Uneinigkeit** unter den Maintainern wird im Issue ausgeredet. Finden sie keinen Konsens, entscheidet die Mehrheit
  der Maintainer; bei Gleichstand die Maintainer der Clouds Sky GmbH, solange Camus bei 0.x ist.
* **Dieses Dokument, die Lizenz, die Regeln für Beiträge und der Verhaltenskodex** ändern sich nur durch einen Pull
  Request, den jeder Maintainer gutgeheißen hat. Camus bleibt unter der [Apache License 2.0](LICENSE): Was beigetragen
  wird, steht unter ihr, ohne Contributor License Agreement (siehe
  [CONTRIBUTING.de.md](CONTRIBUTING.de.md#das-developer-certificate-of-origin)).
* **Releases** macht ein Maintainer, mit einem Tag ihrer Version; [CHANGELOG.de.md](CHANGELOG.de.md) sagt, was jedes
  ändert.

## Maintainer werden

Wer einige Monate beigetragen hat, mit gemergten Änderungen, Reviews der Arbeit anderer, Hilfe in den Issues, und sich
an die Konventionen von Camus hält, kann Maintainer werden. Ein Maintainer schlägt ihn den anderen vor; widerspricht
keiner von ihnen binnen zwei Wochen, und will die Person es, kommt sie ins Team.

Ein Maintainer, der ein Jahr lang nicht aktiv war, wird Maintainer emeritus und verlässt das Team, mit Dank, und ist auf
demselben Weg wieder willkommen. Ein Maintainer, der das Vertrauen des Projekts bricht (eine Sicherheitslücke geheim
gehalten, um sie zu nutzen, eine Änderung am Review vorbei gemergt, andere schlecht behandelt), wird von den anderen
Maintainern entfernt.

## Wie wir miteinander umgehen

Bleib beim Thema, nimm von anderen das Beste an, und kritisiere die Arbeit, nicht die Person.
[CODE_OF_CONDUCT.de.md](CODE_OF_CONDUCT.de.md) sagt, was wir erwarten und was wir nicht hinnehmen, wie man einen
Kommentar meldet, der dagegen verstößt, und was die Maintainer dann tun: korrigieren, verwarnen, auf Zeit oder dauerhaft
sperren, und sagen, warum.
