# overix

`overix` は YAML ベースの軽量な構成管理 CLI です。SSH 経由で複数ホストへ同一 task を同期実行し、`--dry-run` では差分や予定変更を確認できます。

## 状態

- 実装済み: `apply` サブコマンド、SSH 実行、固定 worker 並列、task 単位の同期、`package` / `file` / `copy` / `directory` / `sync` / `template` / `command` / `service`
- 未実装: SSM 接続

## インストール

Homebrew tap から入れる前提です。

```sh
brew tap inamuu/tap
brew install overix
```

## 使い方

```sh
overix init
overix apply -f group/web.yml
overix apply -f group/web.yml --dry-run
overix apply -f group/web.yml --target web1,web2
```

## 初期化

空のディレクトリで最小構成を作るには `init` を使います。

```sh
overix init
```

作成される構成:

```text
.
├── inventory.yml
├── group/
│   └── web.yml
└── tasks/
    └── common.yml
```

既存ファイルは上書きせず、そのまま残します。

## ファイル構成

```text
.
├── inventory.yml
├── group/
│   └── web.yml
└── tasks/
    ├── common.yml
    └── nginx.yml
```

### inventory.yml

```yaml
hosts:
  web1:
    group: web
    connection: ssh
  web2:
    group: web
    connection: ssh
```

### group/web.yml

```yaml
target: web

include:
  - tasks/common.yml
  - tasks/nginx.yml

vars:
  app_user: ec2-user
```

### tasks/nginx.yml

```yaml
tasks:
  - name: install nginx
    package:
      names:
        - nginx

  - name: render nginx.conf
    template:
      src: ./templates/nginx.conf.tmpl
      dest: /etc/nginx/nginx.conf
      mode: "0644"

  - name: restart nginx
    service:
      name: nginx
      state: restarted
```

## 実行仕様

- host 単位で並列実行します。worker 数は固定で `5` です。
- 各 task は全ホストで完了するまで次に進みません。
- 1 台でも失敗した task があれば、その時点で全体を終了します。
- `file` / `template` は `--dry-run` で unified diff を表示します。
- `copy` / `sync` / `package` / `command` / `service` は `--dry-run` で予定変更を表示します。

## 前提

- ローカルに `ssh` / `scp` / `rsync` / `diff` が入っていること
- リモートは Linux 系 OS、`sh` / `systemctl` / `install` / `stat` が使えること
- `package` / `service` / root-owned path を扱う task は、対象ホストで `sudo` 可能であること
- `.ssh/config` をそのまま使うため、inventory のホスト名は SSH alias として解決できること
