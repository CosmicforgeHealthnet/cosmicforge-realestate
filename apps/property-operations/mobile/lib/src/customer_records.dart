part of 'customer_inbox.dart';

class _CustomerRecords extends StatefulWidget {
  const _CustomerRecords(this.parent, this.property);
  final _InboxState parent;
  final InboxProperty property;
  @override
  State<_CustomerRecords> createState() => _CustomerRecordsState();
}

class _CustomerRecordsState extends State<_CustomerRecords> {
  _InboxState get parent => widget.parent;
  SessionController get session => parent.widget.session;
  Gateway get api => parent.api;
  Workspace get workspace => parent.widget.workspace;
  String get property => widget.property.source;
  bool get active => mounted && parent.active;
  bool get business => workspace.kind == WorkspaceKind.business;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  final choices = <String, String>{};
  final dates = <String, DateTime>{};
  CustomerRegister register = CustomerRegister.passes;
  List<InboxRow>? records;
  InboxRow? target;
  String? pass, task, error, notice, intent, media, completion, scan;
  bool write = false,
      busy = false,
      confirmed = false,
      once = false,
      proof = false;
  CancelToken? transfer;
  double? progress;
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  void changed() {
    intent = null;
    confirmed = false;
  }

  void clear() {
    for (final c in fields.values) {
      c.clear();
    }
    choices.clear();
    dates.clear();
    target = null;
    task = error = notice = media = completion = scan = null;
    once = proof = false;
    changed();
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> run(
    Future<void> Function(InboxAccess a) work, {
    bool writing = false,
  }) async {
    if (!active || busy) return;
    setState(() {
      busy = true;
      notice = error = null;
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final member = business
          ? await session.canonicalRequest((s) => api.myAuthority(s, workspace))
          : null;
      if (!active) return;
      final a = InboxAccess(workspace, member);
      write = a.permits('pms:write', property);
      if (!a.permits('pms:read', property) || writing && !write) {
        throw Problem.denied;
      }
      await work(a);
    } catch (e) {
      if (!active) return;
      if ((business && e != Problem.stepUp && e != Problem.invalid) ||
          e == Problem.denied ||
          e == Problem.revoked) {
        records = null;
        clear();
      }
      proof = e == Problem.stepUp;
      error = e is Problem
          ? e.message
          : 'Refresh and check your customer records before trying again.';
    } finally {
      if (active) {
        setState(() {
          busy = false;
          transfer = null;
          progress = null;
        });
        top();
      }
    }
  }

  Future<void> load([String? id]) => run((a) async {
    clear();
    records = null;
    pass = id;
    final list = await session.scopedRequest(
      workspace,
      (s) async => id == null
          ? await api.holderList(s, a, property, register)
          : [await api.holderPass(s, a, property, id)],
    );
    if (list == null) throw session.problem ?? Problem.denied;
    records = list;
  });
  void begin(String action, [InboxRow? row]) {
    setState(() {
      clear();
      task = action;
      target = row;
      if (action == 'OFFER') input('Currency').text = row?['currency'] ?? 'NGN';
    });
    top();
  }

  Future<void> attachment(bool pick) => run((a) async {
    if (pick) {
      final f = await pickProof(parent.widget.picking, () => active);
      if (!active || f == null) return;
      final cancel = CancelToken();
      setState(() {
        transfer = cancel;
        media = completion = scan = null;
        changed();
      });
      media = await session.canonicalRequest(
        (s) => api.uploadProof(
          s,
          'SALE_EVIDENCE',
          f,
          api.newRequestReference(),
          cancel,
          (n, total) {
            if (active && total > 0) setState(() => progress = n / total);
          },
          company: a.member?.org,
        ),
      );
      if (!active) return;
      if (cancel.isCancelled || media == null) {
        throw session.problem ?? Problem.network;
      }
      completion = api.newRequestReference();
    }
    final check = await session.canonicalRequest(
      (s) => api.checkMedia(
        s,
        media!,
        completion: completion,
        company: a.member?.org,
      ),
    );
    if (check == null) throw session.problem ?? Problem.unavailable;
    completion = null;
    scan = '${check.status} · ${check.scan}';
  }, writing: true);
  Future<void> submit() => run((a) async {
    if (!confirmed || task == null) return;
    final r = target, action = task;
    final InboxRow body = {};
    String choice(String name) => choices[name] ?? (throw Problem.invalid);
    String stamp(String name) =>
        dates[name]?.toUtc().toIso8601String() ?? (throw Problem.invalid);
    if (r == null) {
      body.addAll({
        'record_id': value('Record reference'),
        'kind': choice('Customer record'),
      });
      if (register == CustomerRegister.passes) {
        final method = choice('Entry method');
        body.addAll({
          'purpose': choice('Purpose'),
          'method': method,
          'manual_fallback': value('Fallback instructions'),
          'device': value('Entrance or device'),
          'code': ['CODE', 'LOCKBOX'].contains(method)
              ? value('Private entry code')
              : '',
          'one_time': once,
          'starts_at': stamp('Access starts'),
          'ends_at': stamp('Access ends'),
        });
      } else {
        if (media == null ||
            scan != 'READY · CLEAN' ||
            value('Document title').length < 3) {
          throw Problem.invalid;
        }
        body.addAll({
          'media_id': media,
          'category': choice('Category'),
          'title': value('Document title'),
          'expires_at': stamp('Access expires'),
        });
      }
    } else if (register != CustomerRegister.files) {
      final step = action == 'step' ? choice('Action') : action,
          note = value('Explanation');
      body.addAll({'version': r['version'], 'action': step, 'note': note});
      if (step == 'REVOKE' && note.length < 5 ||
          ['OFFER', 'REFUSE'].contains(step) && note.length < 10) {
        throw Problem.invalid;
      }
      if (step == 'DONE') {
        if (value('Evidence reference').length < 3) throw Problem.invalid;
        body['reference'] = value('Evidence reference');
      }
      if (step == 'OFFER') {
        final amount = value('Amount in minor units');
        if (amount.isNotEmpty) {
          final n = int.tryParse(amount),
              currency = value('Currency').toUpperCase();
          if (n == null || n < 1 || !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
            throw Problem.invalid;
          }
          body.addAll({'amount_minor': n, 'currency': currency});
        }
        if (dates['Due date'] != null) {
          body['due_on'] = dates['Due date']!.toIso8601String().substring(
            0,
            10,
          );
        }
        if (amount.isEmpty &&
            body['due_on'] == null &&
            [
              'REFUND',
              'COMPENSATION',
              'CANCEL_WITH_REFUND',
            ].contains(r['wanted'])) {
          throw Problem.invalid;
        }
      }
    }
    intent ??= api.newRequestReference();
    final result = await session.scopedRequest(
      workspace,
      (s) => api.changeHolderRecord(
        s,
        a,
        property,
        register,
        body,
        intent!,
        id: r?['id'],
      ),
      write: true,
    );
    if (!active) return;
    if (result == null) throw session.problem ?? Problem.denied;
    clear();
    records = [result, ...?records?.where((v) => v['id'] != result['id'])];
    notice = result['state'] != null
        ? 'Recorded · ${displayWords(result['state'])}'
        : result['withdrawn_at'] != null
        ? 'File access withdrawn.'
        : 'File shared.';
  }, writing: true);
  Widget button(String title, VoidCallback press) =>
      OutlinedButton(onPressed: busy ? null : press, child: Text(title));
  Widget field(
    String label, {
    int max = 200,
    bool secret = false,
    bool numeric = false,
  }) => TextField(
    controller: input(label),
    maxLength: max,
    enabled: !busy,
    enableSuggestions: !secret,
    autocorrect: !secret,
    obscureText: secret,
    enableIMEPersonalizedLearning: !secret,
    keyboardType: numeric ? TextInputType.number : TextInputType.text,
    decoration: InputDecoration(labelText: label),
    onChanged: (_) => setState(changed),
  );
  Widget menu(String label, List<String> items) =>
      DropdownButtonFormField<String>(
        key: ValueKey(label),
        initialValue: choices[label],
        decoration: InputDecoration(labelText: label),
        isExpanded: true,
        items: [
          for (final v in items)
            DropdownMenuItem(value: v, child: Text(displayWords(v))),
        ],
        onChanged: busy
            ? null
            : (v) => setState(() {
                changed();
                choices[label] = v!;
                if (label == 'Entry method') {
                  input('Private entry code').clear();
                }
              }),
      );
  Widget date(String name, {bool day = false}) {
    final value = dates[name];
    return button(
      value == null
          ? name
          : '$name · ${(day ? DateFormat.yMMMd() : DateFormat.yMMMd().add_jm()).format(value)}',
      () async {
        final now = DateTime.now();
        final d = await showDatePicker(
          context: context,
          initialDate: value ?? now,
          firstDate: DateTime(now.year - 1),
          lastDate: DateTime(now.year + 5),
        );
        if (!mounted || !active || d == null) return;
        final t = day
            ? const TimeOfDay(hour: 0, minute: 0)
            : await showTimePicker(
                context: context,
                initialTime: TimeOfDay.fromDateTime(value ?? now),
              );
        if (!active || t == null) return;
        setState(() {
          changed();
          dates[name] = DateTime(d.year, d.month, d.day, t.hour, t.minute);
        });
      },
    );
  }

  List<String> actions(InboxRow r) {
    final live = ['VALID', 'NOT_YET'].contains(r['state']);
    return [
      if (live) ...[
        'HANDED_OVER',
        'MANUAL_ACCESS',
        'COMPROMISED',
        if (r['device_failed_at'] == null) 'DEVICE_FAILED',
        'REVOKE',
      ],
      if (['KEY', 'CARD'].contains(r['method']) &&
          (live || r['reset_due'] == true))
        'RETURNED',
      if (r['device_failed_at'] != null) 'DEVICE_WORKS',
      if (!live && r['reset_due'] == true) 'RESET_DONE',
    ];
  }

  List<Widget> composer() {
    final r = target;
    final access = register == CustomerRegister.passes;
    return [
      if (r == null) ...[
        menu(
          'Customer record',
          access
              ? ['viewing', 'tenancy', if (!business) 'shortlet']
              : [
                  'tenancy',
                  if (business) ...[
                    'sale_transaction',
                    'land_transaction',
                    'development_allocation',
                  ] else ...[
                    'sale',
                    'shortlet',
                  ],
                ],
        ),
        field('Record reference', max: 36),
        const Text(
          'Use the reference from this property’s customer record. Check the recipient before continuing.',
        ),
        if (access) ...[
          menu('Purpose', [
            'VIEWING',
            'CHECK_IN',
            'OCCUPANCY',
            'MAINTENANCE',
            'MOVE_IN',
            'MOVE_OUT',
          ]),
          menu('Entry method', [
            'KEY',
            'CARD',
            'IN_PERSON',
            'CODE',
            'LOCKBOX',
            'DIGITAL_KEY',
          ]),
          field('Entrance or device'),
          if (['CODE', 'LOCKBOX'].contains(choices['Entry method']))
            field('Private entry code', secret: true, max: 64),
          field('Fallback instructions', max: 1000),
          const Text(
            'Provide a fallback for electronic access. Keep codes out of these instructions. Configure the lock separately.',
          ),
          const Text(
            'Use local time. Limit visits, maintenance and moves to 24 hours.',
          ),
          date('Access starts'),
          date('Access ends'),
          CheckboxListTile(
            value: once,
            title: const Text('Single use'),
            onChanged: busy
                ? null
                : (v) => setState(() {
                    once = v == true;
                    changed();
                  }),
          ),
        ] else ...[
          menu('Category', [
            'TITLE',
            'SURVEY',
            'PLANNING',
            'VALUATION',
            'INSPECTION',
            'TAX',
            'LEGAL',
            'FINANCIAL',
            'SPECIFICATION',
            'PROGRESS',
            'OTHER',
          ]),
          field('Document title'),
          date('Access expires'),
          const Text(
            'Choose an expiry within a year. Customers can keep downloaded copies.',
          ),
          button('Choose document', () => attachment(true)),
          if (media != null) ...[
            Text(scan ?? 'Awaiting scan'),
            if (scan != 'READY · CLEAN')
              button('Check document', () => attachment(false)),
          ],
        ],
      ] else ...[
        Text(r['title'] ?? '', style: Theme.of(context).textTheme.titleMedium),
        Text('Reference · ${r["id"]}'),
        if (access) ...[
          menu('Action', actions(r)),
          if (choices['Action'] == 'REVOKE')
            const Text(
              'Explain why in at least five characters. Arrange another working way in for residents first.',
            ),
          field('Explanation', max: 1000),
        ] else if (register == CustomerRegister.files)
          const Text(
            'Withdraw future access. The customer may have saved earlier copies.',
          )
        else ...[
          Text('${displayWords(task!)} · ${displayWords(r["wanted"])}'),
          Text(r['statement']),
          if (task == 'OFFER') ...[
            const Text(
              'Enter an amount and currency or a date for monetary remedies. The offer moves no funds.',
            ),
            field('Amount in minor units', numeric: true, max: 18),
            field('Currency', max: 3),
            date('Due date', day: true),
          ],
          if (task == 'DONE')
            field('Evidence reference')
          else
            const Text('Explain your decision in at least ten characters.'),
          field('Explanation', max: 2000),
        ],
      ],
      CheckboxListTile(
        title: Text(
          'I confirm this action in ${workspace.title} for ${widget.property.label}.',
        ),
        value: confirmed,
        onChanged: busy ? null : (v) => setState(() => confirmed = v == true),
      ),
      FilledButton(
        onPressed:
            busy ||
                proof ||
                !confirmed ||
                task == 'share' && scan != 'READY · CLEAN'
            ? null
            : submit,
        child: const Text('Confirm action'),
      ),
      button('Cancel', () {
        setState(clear);
        top();
      }),
    ];
  }

  List<Widget> row(InboxRow r) {
    final deal = r['deal'] ?? r;
    return [
      const Divider(),
      Text(
        r['title'] ?? displayWords(r['status']),
        style: Theme.of(context).textTheme.titleMedium,
      ),
      Text('${displayWords(deal["kind"])} · ${deal["record_id"]}'),
      if (register == CustomerRegister.passes) ...[
        Text(
          '${displayWords(r["purpose"])} · ${displayWords(r["method"])} · ${displayWords(r["state"])}',
        ),
        Text('${_when(r["starts_at"])} – ${_when(r["ends_at"])}'),
        Text(
          '${r["one_time"] ? "Single use" : "Multiple entry"} · ${r["device"]}',
        ),
        if (r['reset_due'] == true)
          const Text(
            'Reset the lock or collect the key, then record completion.',
          ),
        if (r['device_failed_at'] != null)
          Text('Device failed · ${_when(r["device_failed_at"])}'),
        if (pass == null)
          button('Review pass · ${r["id"].substring(28)}', () => load(r['id']))
        else ...[
          Text('Pass · $pass'),
          if (r['manual_fallback'] != '')
            Text('Fallback · ${r["manual_fallback"]}'),
          if (write && actions(r).isNotEmpty)
            button('Update pass', () => begin('step', r)),
        ],
      ] else if (register == CustomerRegister.financing) ...[
        Text('Request · ${r["request_id"]}'),
        Text('Updated · ${_when(r["updated_at"])}'),
      ] else if (register == CustomerRegister.files) ...[
        Text('${displayWords(r["category"])} · ${r["reads"]} reads'),
        if (r['last_read_at'] != null)
          Text('Last opened · ${_when(r["last_read_at"])}'),
        if (r['withdrawn_at'] != null)
          Text('Withdrawn · ${_when(r["withdrawn_at"])}')
        else ...[
          Text('Access ends · ${_when(r["expires_at"])}'),
          if (write) button('Withdraw access', () => begin('withdraw', r)),
        ],
      ] else ...[
        Text(
          '${displayWords(r["state"])} · ${displayWords(r["reason"])} · ${displayWords(r["wanted"])}',
        ),
        Text(r['statement']),
        Text('Respond by ${_when(r["answer_by"])}'),
        ExpansionTile(
          title: const Text('Recorded facts'),
          children: [
            Text(
              r['facts_support_it']
                  ? 'The facts support the request.'
                  : 'You can still offer a remedy if the facts do not establish this reason.',
            ),
            Text(const JsonEncoder.withIndent('  ').convert(r['facts'])),
          ],
        ),
        if (r['answer'] != '') Text(r['answer']),
        if (r['amount_minor'] != null)
          Text('${r["currency"]} · ${r["amount_minor"]} minor units'),
        if (r['due_on'] != null) Text('Due · ${r["due_on"].substring(0, 10)}'),
        if (r['reference'] != '') Text('Reference · ${r["reference"]}'),
        if (write && ['ASKED', 'OFFERED'].contains(r['state'])) ...[
          button('Offer remedy', () => begin('OFFER', r)),
          button('Refuse request', () => begin('REFUSE', r)),
        ],
        if (write && r['state'] == 'ACCEPTED')
          button('Record completion', () => begin('DONE', r)),
      ],
      if (r['history'] != null)
        ExpansionTile(
          title: const Text('History'),
          children: [
            for (final e in r['history'])
              ListTile(
                title: Text(
                  '${displayWords(e["action"])} · ${displayWords(e["by"])}',
                ),
                subtitle: Text('${_when(e["at"])}\n${e["note"]}'),
              ),
          ],
        ),
    ];
  }

  @override
  Widget build(BuildContext context) => ListView(
    controller: scroll,
    padding: const EdgeInsets.all(18),
    children: [
      Text(workspace.title),
      Text(
        widget.property.label,
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      if (busy) LinearProgressIndicator(value: progress),
      if (transfer != null)
        TextButton(
          onPressed: () => transfer?.cancel(),
          child: const Text('Cancel upload'),
        ),
      if (error != null || notice != null)
        Semantics(liveRegion: true, child: Text(error ?? notice!)),
      if (proof)
        SecurityProof(
          session: session,
          api: api,
          busy: busy,
          confirm: (method, code, challenge) => run((a) async {
            final ok = await session.canonicalRequest(
              (s) => api.confirmAccountProof(
                s,
                method,
                code,
                challenge: challenge,
              ),
            );
            if (ok != true) throw session.problem ?? Problem.denied;
            proof = false;
            confirmed = false;
            notice =
                'Security confirmed. Check your choices before resubmitting.';
          }),
        ),
      if (task != null)
        ...composer()
      else ...[
        button('Change property', parent.closeRecords),
        Wrap(
          spacing: 8,
          children: [
            for (final t in CustomerRegister.values)
              ChoiceChip(
                label: Text(t.label),
                selected: register == t,
                onSelected: busy
                    ? null
                    : (_) {
                        register = t;
                        load();
                      },
              ),
          ],
        ),
        if (pass != null) button('All passes', () => load()),
        button('Refresh records', () => load(pass)),
        if (register == CustomerRegister.financing)
          const Text(
            'Customers control the status they share. Financing does not guarantee payment.',
          ),
        if (write &&
            records != null &&
            register == CustomerRegister.passes &&
            pass == null)
          button('Issue access pass', () => begin('issue')),
        if (write && records != null && register == CustomerRegister.files)
          button('Share document', () => begin('share')),
        if (records != null && pass == null)
          Text(
            records!.isEmpty
                ? 'No records available for this property.'
                : 'Up to 200 recent records',
          ),
        for (final item in records ?? <InboxRow>[]) ...row(item),
      ],
    ].map((v) => Padding(padding: const EdgeInsets.only(bottom: 10), child: v)).toList(),
  );
}
