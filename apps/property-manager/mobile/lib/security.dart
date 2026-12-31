part of 'main.dart';

class RecoveryScreen extends StatefulWidget {
  const RecoveryScreen(this.g, {super.key});
  final Gateway g;
  @override
  State<RecoveryScreen> createState() => _RecoveryState();
}

class _RecoveryState extends State<RecoveryScreen> {
  Gateway get g => widget.g;
  ManagerClient get sdk => g.sdk;
  String get slot => '${g.storageKey}.recovery';
  final previous = TextEditingController(),
      contact = TextEditingController(),
      code = TextEditingController(),
      name = TextEditingController(),
      cancel = TextEditingController();
  String token = '', status = '', notice = '';
  bool busy = false;
  P025Result? challenge;
  final evidence = <String>{};
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        run(() async {
          token = await g.storage.read(key: slot) ?? '';
          if (token.isNotEmpty) await refresh();
        });
      }
    });
  }

  @override
  void dispose() {
    for (final f in [previous, contact, code, name, cancel]) {
      f.dispose();
    }
    super.dispose();
  }

  Future<void> run(Future<void> Function() action) async {
    if (busy) return;
    setState(() {
      busy = true;
      notice = '';
    });
    try {
      await action();
    } catch (e) {
      if (mounted) setState(() => notice = describe(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Json field(TextEditingController c) => {
    c.text.contains('@') ? 'email' : 'phone': c.text.trim(),
  };
  Future<void> refresh() async {
    final r = await sdk.p029(body: P029Body({'recovery_token': token}));
    if (const [
      'COMPLETED',
      'REFUSED',
      'CANCELLED',
      'EXPIRED',
    ].contains(r.status)) {
      await forget();
      notice = r.status == 'COMPLETED'
          ? 'Sign in with your new contact. Previous sessions have been closed.'
          : 'Your sign-in details were not changed. Start another request if you still need access.';
    } else if (r.status == 'IN_REVIEW') {
      notice =
          'We’re reviewing your documents. Return here on this device to check the decision.';
    }
    status = r.status;
    if (r.ready_at != null) notice = 'Ready after ${when(r.ready_at!)}';
  }

  Future<void> forget() async {
    await g.storage.delete(key: slot);
    token = '';
    status = '';
    challenge = null;
    evidence.clear();
    code.clear();
    if (mounted) setState(() {});
  }

  Widget input(String label, TextEditingController c, {bool secret = false}) =>
      TextField(
        controller: c,
        obscureText: secret,
        enabled: !busy,
        autocorrect: false,
        enableSuggestions: false,
        decoration: InputDecoration(labelText: label),
      );
  Widget button(String text, Future<void> Function() fn) =>
      FilledButton(onPressed: busy ? null : () => run(fn), child: Text(text));
  Widget file(String kind, bool camera) => OutlinedButton(
    onPressed: busy
        ? null
        : () => run(() async {
            g.picking = true;
            try {
              final bytes = await chooseProof(camera);
              if (!mounted || bytes == null) return;
              try {
                await sendRecoveryFile(g, bytes, token, kind, (s) {
                  if (mounted) setState(() => notice = s);
                });
                evidence.add(kind);
                notice = 'File sent for security checks.';
              } finally {
                bytes.fillRange(0, bytes.length, 0);
              }
            } finally {
              g.picking = false;
            }
          }),
    child: Text(camera ? 'Take photo' : 'Choose file'),
  );
  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Identity recovery')),
    body: SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          if (busy) const LinearProgressIndicator(),
          if (status.isNotEmpty)
            Text(
              title(status),
              style: Theme.of(context).textTheme.headlineSmall,
            ),
          if (notice.isNotEmpty)
            Semantics(liveRegion: true, child: Text(notice)),
          if (status == 'COMPLETED')
            FilledButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Back to sign in'),
            )
          else if (token.isEmpty && challenge == null) ...[
            const Text(
              'Verify a contact you control and submit your identity for review. Approval does not sign you in.',
            ),
            input('Previous email or phone', previous),
            input('Contact you can access now', contact),
            button('Request recovery code', () async {
              status = '';
              challenge = await sdk.p025(
                body: P025Body({
                  'account': field(previous),
                  'contact': field(contact),
                }),
              );
            }),
            ExpansionTile(
              title: const Text('Stop a recovery you didn’t request'),
              children: [
                input('Cancellation code from notice', cancel, secret: true),
                NativeDecision('Cancel recovery', (_) async {
                  await sdk.p026(
                    body: P026Body({'cancel_code': cancel.text.trim()}),
                  );
                }, () => Navigator.pop(context)),
              ],
            ),
          ] else if (token.isEmpty) ...[
            Text(
              'Check your messages. The code expires at ${when(challenge!.expires_at)}.',
            ),
            input('Verification code', code, secret: true),
            button('Verify contact', () async {
              final r = await sdk.p031(
                body: P031Body({
                  'challenge_id': challenge!.challenge_id,
                  'code': code.text.trim(),
                }),
              );
              code.clear();
              token = r.recovery_token;
              await g.storage.write(key: slot, value: token);
              status = 'EVIDENCE_NEEDED';
            }),
            TextButton(
              onPressed: busy
                  ? null
                  : () => setState(() {
                      code.clear();
                      challenge = null;
                    }),
              child: const Text('Request a new code'),
            ),
          ] else ...[
            if (status == 'EVIDENCE_NEEDED') ...[
              const Text(
                'Upload both documents. If you already sent them on this device, try submitting for review.',
              ),
              for (final kind in ['IDENTITY_DOCUMENT', 'PHOTO_WITH_DOCUMENT'])
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(title(kind)),
                  subtitle: Wrap(
                    children: [
                      if (evidence.contains(kind))
                        const Text('Sent for scanning'),
                      file(kind, false),
                      file(kind, true),
                    ],
                  ),
                ),
              input('Full name on document', name),
              if (!busy)
                NativeDecision('Submit for identity review', (_) async {
                  final result = await sdk.p030(
                    body: P030Body({
                      'full_name': name.text.trim(),
                      'recovery_token': token,
                    }),
                  );
                  if (mounted) {
                    setState(() {
                      status = result.status;
                      notice = '';
                    });
                  }
                }, () {}),
            ],
            button('Check recovery status', refresh),
            if (!busy) ...[
              NativeDecision(
                'Cancel recovery',
                (_) async {
                  await sdk.p026(body: P026Body({'recovery_token': token}));
                  await forget();
                },
                () {
                  if (mounted) Navigator.pop(context);
                },
              ),
              NativeDecision('Forget this recovery on this device', (_) async {
                await forget();
              }, () {}),
            ],
          ],
        ],
      ),
    ),
  );
}

class SecurityPanel extends StatelessWidget {
  const SecurityPanel(this.g, this.reload, {super.key});
  final Gateway g;
  final VoidCallback reload;
  @override
  Widget build(BuildContext context) {
    final sdk = g.sdk;
    return ExpansionTile(
      title: const Text('Security & privacy'),
      children: [
        _ConfirmIdentity(sdk),
        for (final email in [true, false]) _ContactUpdate(sdk, email, reload),
        ExpansionTile(
          title: const Text('Recognised devices'),
          children: [
            _CursorPages<P062Result>(
              (page) => sdk.p062(query: P062Query(page)),
              (d) => records(
                d.items.map(
                  (x) => Column(
                    children: [
                      ListTile(
                        title: Text(
                          x.current
                              ? 'This device'
                              : "${x.name.isEmpty ? 'Earlier device' : x.name} · ${x.id.length >= 6 ? x.id.substring(x.id.length - 6) : x.id}",
                        ),
                        subtitle: Text(
                          '${x.platform} · ${when(x.last_seen_at)}',
                        ),
                      ),
                      if (x.revoked_at == null)
                        NativeDecision(
                          x.current
                              ? 'Remove this device and sign out'
                              : 'Remove device',
                          (key) async {
                            await sdk.p063(path: P063Path({'id': x.id}));
                            if (x.current) await g.clear();
                          },
                          reload,
                        )
                      else
                        const Text('Removed'),
                    ],
                  ),
                ),
              ),
              (d) => d.next_cursor,
              'devices',
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Recent security events'),
          children: [
            _CursorPages<P249Result>(
              (page) => sdk.p249(query: P249Query(page)),
              (d) => records(
                d.items.map(
                  (x) => ListTile(
                    title: Text(title(x.kind)),
                    subtitle: Text(when(x.created_at)),
                  ),
                ),
              ),
              (d) => d.next_cursor,
              'events',
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Delivery preferences'),
          children: [Load(() => sdk.p169(), (d) => _Channels(d, sdk, reload))],
        ),
        ExpansionTile(
          title: const Text('Consent'),
          children: [
            Load(
              () => sdk.p054(),
              (d) => records(
                d.items.map(
                  (x) => NativeDecision(
                    '${x.granted ? 'Withdraw' : 'Grant'} · ${title(x.purpose)}',
                    (key) async {
                      await sdk.p055(
                        key: key,
                        body: P055Body({
                          'purpose': x.purpose,
                          'granted': !x.granted,
                        }),
                      );
                    },
                    reload,
                  ),
                ),
              ),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Privacy requests'),
          children: [
            Load(
              () => sdk.p180(),
              (d) => records(
                d.items.map(
                  (x) => ListTile(
                    title: Text(title(x.kind)),
                    subtitle: Text(title(x.state)),
                    trailing: x.document_state != 'READY'
                        ? null
                        : NativeDecision('Save PDF', (_) async {
                            final t = await sdk.p182(
                              path: P182Path({'request_id': x.id}),
                            );
                            if (context.mounted) {
                              await savePrivatePdf(
                                g,
                                t.download.data,
                                t.media_id,
                                'ownesto-private',
                              );
                            }
                          }, () {}),
                  ),
                ),
              ),
            ),
            for (final kind in [
              'ACCESS',
              'EXPORT',
              'RECTIFICATION',
              'RESTRICTION',
              'ERASURE',
            ])
              _Reason(
                'Request ${title(kind).toLowerCase()}',
                (v, key) => sdk.p181(
                  key: key,
                  body: P181Body({'kind': kind, 'details': v}),
                ),
                reload,
              ),
          ],
        ),
        ExpansionTile(
          title: const Text('Close manager account'),
          children: [
            const Text(
              'Access ends immediately on all devices. Records remain for their legal retention period. Resolve open obligations and use “Confirm your identity” first.',
            ),
            NativeDecision('Close account permanently', (key) async {
              await sdk.p001(key: key, body: P001Body({}));
              await g.clear();
            }, () {}),
          ],
        ),
        NativeDecision('Sign out everywhere', (_) async {
          await sdk.p033();
          await g.clear();
        }, () {}),
      ],
    );
  }
}

class _ContactUpdate extends StatefulWidget {
  const _ContactUpdate(this.sdk, this.email, this.reload);
  final ManagerClient sdk;
  final bool email;
  final VoidCallback reload;
  @override
  State<_ContactUpdate> createState() => _ContactState();
}

class _ContactState extends State<_ContactUpdate> {
  String address = '', code = '';
  P024Result? challenge;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: Text(widget.email ? 'Change email' : 'Change phone'),
    children: [
      if (challenge == null) ...[
        TextField(
          onChanged: (s) => address = s.trim(),
          keyboardType: widget.email
              ? TextInputType.emailAddress
              : TextInputType.phone,
          decoration: InputDecoration(
            labelText: widget.email
                ? 'New email'
                : 'New phone with country code',
          ),
        ),
        NativeDecision('Verify new contact', (_) async {
          final next = widget.email
              ? await widget.sdk.p024(body: P024Body({'new_email': address}))
              : P024Result(
                  (await widget.sdk.p037(
                    body: P037Body({'phone': address}),
                  )).data,
                );
          if (mounted) setState(() => challenge = next);
        }, () {}),
      ] else ...[
        Text(
          'Code sent to ${challenge!.destination_hint}. Expires at ${when(challenge!.expires_at)}.',
        ),
        TextField(
          obscureText: true,
          onChanged: (s) => code = s.trim(),
          keyboardType: TextInputType.number,
          maxLength: 6,
          decoration: const InputDecoration(labelText: 'Verification code'),
        ),
        NativeDecision('Confirm contact change', (_) async {
          final body = {'challenge_id': challenge!.challenge_id, 'code': code};
          if (widget.email) {
            await widget.sdk.p023(body: P023Body(body));
          } else {
            await widget.sdk.p036(body: P036Body(body));
          }
        }, widget.reload),
        TextButton(
          onPressed: () => setState(() {
            code = '';
            challenge = null;
          }),
          child: const Text('Request another code'),
        ),
      ],
    ],
  );
}

class _Channels extends StatefulWidget {
  const _Channels(this.data, this.sdk, this.reload);
  final P169Result data;
  final ManagerClient sdk;
  final VoidCallback reload;
  @override
  State<_Channels> createState() => _ChannelState();
}

class _ChannelState extends State<_Channels> {
  late final enabled = widget.data.channels.toSet();
  late bool quiet = widget.data.quiet_hours != null;
  late String start = widget.data.quiet_hours?.start ?? '22:00',
      end = widget.data.quiet_hours?.end ?? '07:00',
      zone = widget.data.timezone;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      for (final c in ['IN_APP', 'EMAIL', 'SMS', 'WHATSAPP'])
        CheckboxListTile(
          value: enabled.contains(c),
          title: Text(title(c)),
          onChanged: (v) => setState(() {
            if (v == true) {
              enabled.add(c);
            } else {
              enabled.remove(c);
            }
          }),
        ),
      const Text(
        'Only supported channels receive routine notices. Security alerts may still be sent.',
      ),
      TextFormField(
        initialValue: zone,
        onChanged: (v) => zone = v.trim(),
        decoration: const InputDecoration(labelText: 'Time zone'),
      ),
      SwitchListTile(
        title: const Text('Quiet hours for email'),
        value: quiet,
        onChanged: (v) => setState(() => quiet = v),
      ),
      if (quiet) ...[
        TextFormField(
          initialValue: start,
          onChanged: (v) => start = v.trim(),
          decoration: const InputDecoration(labelText: 'From (24 hour HH:mm)'),
        ),
        TextFormField(
          initialValue: end,
          onChanged: (v) => end = v.trim(),
          decoration: const InputDecoration(labelText: 'Until (24 hour HH:mm)'),
        ),
      ],
      NativeDecision('Save preferences', (key) async {
        await widget.sdk.p170(
          key: key,
          body: P170Body({
            'version': widget.data.version,
            'channels': enabled.toList(),
            'locale': widget.data.locale,
            'timezone': zone,
            'accessibility': ?widget.data.accessibility,
            if (quiet) 'quiet_hours': {'start': start, 'end': end},
          }),
        );
      }, widget.reload),
    ],
  );
}
