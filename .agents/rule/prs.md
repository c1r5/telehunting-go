# Regras de pull request deste repositório

## Checklist da issue

Esta regra substitui o ponto de `development.md` e `prs.md` que marca o item da checklist só no `merged`.

O item do step na checklist da issue pai passa a `- [x]` quando o step termina: o pull request do step está aberto e o build, o `go vet` e o `go test ./...` passaram. A marcação não espera o merge.

A sub-issue do step segue a regra comum. Ela fecha quando o pull request fica `merged`, pelo `Fixes #N` do corpo.

Pull request `closed` sem merge volta o item para `- [ ]`.
