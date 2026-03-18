:::writing{variant=“standard” id=“73582”}

overix CLI SPEC (skills.md)

概要

overix は軽量な構成管理CLIツール。
YAMLベースでVMに対して構成適用を行う。
SSHおよびSSM接続に対応（MVPはSSH）。

⸻

基本方針
  • 単一バイナリ（Go）
  • YAMLベース
  • 冪等性あり
  • stateファイルは持たない
  • dry-run対応（diffあり）
  • 並列実行（固定数）
  • 失敗時は同一taskまで全ホスト実行後停止

⸻

CLI仕様

overix apply -f group/xxx.yml

オプション
  • -f, --file : group定義ファイル
  • --dry-run : dryrun実行
  • --target : 特定グループ/ホスト指定（将来拡張）

⸻

ディレクトリ構成（例）

.
├── inventory.yml
├── group/
│   └── web.yml
├── tasks/
│   ├── common.yml
│   └── nginx.yml


⸻

inventory仕様

hosts:
  web1:
    group: web
    connection: ssh
  web2:
    group: web
    connection: ssm
    profile: default

フィールド
  • group: グループ名
  • connection: ssh | ssm
  • profile: SSM時のみ使用

⸻

groupファイル仕様

target: web

include:
  - tasks/common.yml
  - tasks/nginx.yml

vars:
  app_user: ec2-user

フィールド
  • target: 実行対象グループ
  • include: 実行順でtaskファイル指定
  • vars: テンプレート変数

⸻

tasksファイル仕様

tasks:
  - name: install nginx
    package:
      names:
        - nginx

  - name: create file
    file:
      path: /tmp/test.txt
      content: hello
      mode: "0644"

  - name: copy file
    copy:
      src: ./files/a.txt
      dest: /tmp/a.txt

  - name: create dir
    directory:
      path: /tmp/sample
      mode: "0755"

  - name: copy dir
    sync:
      src: ./dir/
      dest: /tmp/dir/

  - name: template
    template:
      src: ./templates/config.tmpl
      dest: /etc/config.conf

  - name: run command
    command:
      cmd: echo hello

  - name: service restart
    service:
      name: nginx
      state: restarted


⸻

サポートモジュール

package
  • names: array
  • state: present（デフォルト）
  • apt / yum 自動判定

⸻

file
  • path
  • content
  • mode
→ 差分があれば更新

⸻

copy
  • src
  • dest
→ hash比較で差分更新

⸻

directory
  • path
  • mode
→ 存在しなければ作成

⸻

sync（ディレクトリコピー）
  • src
  • dest
→ rsync的差分同期

⸻

template
  • src
  • dest
→ Go template使用 / 差分更新あり

⸻

command
  • cmd
→ 毎回実行

⸻

service
  • name
  • state: started | stopped | restarted

⸻

dry-run仕様
  • file/template: diff表示
  • copy/sync: 変更予定表示
  • package: install予定表示
  • command: 実行予定表示

⸻

並列実行
  • 固定worker数（例: 5）
  • host単位で並列実行

⸻

エラーハンドリング
  • task単位で同期
  • 全ホストで同一task実行
  • 1台でも失敗したら次のtaskに進まず終了

⸻

テンプレート

Go template使用

例:

{{ .app_user }}


⸻

SSH仕様
  • .ssh/config を使用
  • host名のみ指定

⸻

SSM仕様
  • AWS SDK使用
  • profile指定対応

⸻

冪等性
  • package: インストール済みならskip
  • file: 内容差分で更新
  • copy: hash比較
  • directory: 存在チェック
  • sync: 差分同期
  • template: 差分更新
  • command: 常に実行

⸻

非対応（MVP）
  • loop構文（将来対応）
  • 条件分岐
  • handler
  • state管理

⸻

将来拡張
  • loop対応
  • 並列数指定
  • ログ出力
  • plugin化
  • diff詳細表示
  • rollback

⸻

設計方針
  • シンプルで理解しやすい構造
  • Ansibleより軽量
  • 2階層構造（group → tasks）
  • 宣言的 + CLI重視
:::
