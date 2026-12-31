part of 'professional_services.dart';

class _RoomDocuments extends StatefulWidget {
  const _RoomDocuments(this.area, this.mandate, this.back);
  final ProfessionalServices area;
  final ClientMandate mandate;
  final VoidCallback back;
  @override
  State<_RoomDocuments> createState() => _RoomDocumentsState();
}

class _RoomDocumentsState extends State<_RoomDocuments> {
  final source = TextEditingController(), purpose = TextEditingController();
  List<RoomDocument>? documents;
  ProfessionalServices get area => widget.area;
  Gateway get api => area.api;
  Workspace get ws => area.workspace;
  RoomDocument? item;
  ProofFile? file;
  String? notice, error, media, status;
  double? progress;
  bool busy = false, consent = false;
  CancelToken? transfer;
  final intents = <String, String>{};
  String intent(String key) =>
      intents.putIfAbsent(key, api.newRequestReference);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    source.dispose();
    purpose.dispose();
    super.dispose();
  }

  Future<T?> run<T>(
    Future<T> Function(Session) op, {
    bool write = false,
  }) async {
    await area.session.waitUntilIdle();
    if (!mounted) return null;
    return area.session.scopedRequest(ws, op, write: write);
  }

  Future<void> load([String? message]) async {
    if (busy) return;
    setState(() {
      busy = true;
      consent = false;
      progress = null;
      notice = message;
      error = null;
      item = null;
      file = null;
      media = null;
      status = null;
      documents = null;
      source.clear();
      purpose.clear();
      intents.clear();
    });
    final rows = await run(
      (s) => api.sharedDocuments(s, ws, widget.mandate.id),
    );
    if (!mounted) return;
    setState(() {
      documents = rows;
      busy = false;
      if (rows == null) error = 'Could not load the current document list.';
    });
  }

  Future<void> choose() async {
    setState(() {
      busy = true;
      error = null;
      notice = null;
    });
    try {
      final picked = await pickProof(area.picking ?? (_) {}, () => mounted);
      if (!mounted || picked == null) return;
      if (picked.name.length > 200) throw Problem.invalid;
      if (picked.digest != file?.digest) {
        media = null;
        status = null;
        progress = null;
      }
      file = picked;
    } catch (_) {
      error =
          'Choose a PDF, JPEG or PNG up to 15 MB, with a filename under 201 characters.';
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> upload() async {
    final doc = item, f = file;
    if (busy || doc == null || f == null) return;
    final token = CancelToken();
    setState(() {
      busy = true;
      transfer = token;
      error = null;
      progress = 0;
    });
    media ??= await run(
      (s) => api.reserveDocument(
        s,
        ws,
        doc,
        f,
        intent('reserve:${f.name}:${f.digest}'),
      ),
      write: true,
    );
    if (!mounted) return;
    if (media != null && !token.isCancelled) {
      status = await run(
        (s) => api.sendDocument(
          s,
          ws,
          media!,
          f,
          intent('complete:$media'),
          token,
          (v) {
            if (mounted) setState(() => progress = v.clamp(0, 1).toDouble());
          },
        ),
        write: true,
      );
    }
    if (!mounted) return;
    setState(() {
      busy = false;
      transfer = null;
      if (status == null) {
        error = 'Upload interrupted. Resume to check which parts arrived.';
      } else {
        file = null;
        progress = null;
      }
    });
  }

  Future<void> check() async {
    setState(() {
      busy = true;
      error = null;
    });
    final result = await run((s) => api.documentScan(s, ws, media!));
    if (mounted) {
      setState(() {
        busy = false;
        if (result == null) {
          error = 'Scan result unavailable. Try again.';
        } else {
          status = result;
        }
      });
    }
  }

  Future<void> share() async {
    if (!consent || busy || status != 'READY') return;
    final text = source.text.trim();
    if (text.length < 3) {
      setState(() => error = 'Describe where this document came from.');
      return;
    }
    setState(() {
      busy = true;
      error = null;
    });
    final record = await run(
      (s) => api.attachRoomFile(
        s,
        ws,
        item!,
        media!,
        text,
        intent('attach:$media:$text'),
      ),
      write: true,
    );
    if (!mounted) return;
    setState(() {
      busy = false;
      if (record == null) {
        error =
            'Sharing unconfirmed. Check the latest document and scan result.';
      }
    });
    if (record != null) {
      await load('${record.label} · Provided · Revision ${record.revision}');
    }
  }

  Future<void> download() async {
    final d = item!, text = purpose.text.trim();
    if (text.length < 3) {
      setState(() => error = 'Describe why you need this document.');
      return;
    }
    final token = CancelToken();
    setState(() {
      busy = true;
      transfer = token;
      error = null;
      notice = null;
    });
    final bytes = await run(
      (s) => api.openRoomFile(s, ws, d, text, api.newRequestReference(), token),
      write: true,
    );
    if (!mounted) return;
    transfer = null;
    if (bytes == null || token.isCancelled) {
      setState(() {
        busy = false;
        error = token.isCancelled
            ? 'Download cancelled.'
            : 'File unavailable. Check your access and the file size.';
      });
      return;
    }
    final mime = d.raw['mime_type'];
    final ext = switch (mime) {
      'application/pdf' => 'pdf',
      'image/jpeg' => 'jpg',
      'image/png' => 'png',
      _ => 'bin',
    };
    final picking = area.picking;
    picking?.call(true);
    try {
      final uri = await FilePicker.saveFile(
        fileName: 'Ownesto-${d.id}.$ext',
        mimeType: mime,
        bytes: bytes,
      );
      if (mounted) {
        notice = uri == null
            ? 'Save cancelled.'
            : 'File saved to the selected location.';
      }
    } catch (_) {
      error = 'Could not save this document.';
    } finally {
      picking?.call(false);
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final d = item, theme = Theme.of(context).textTheme;
    return ListView(
      key: ValueKey(d?.id),
      padding: const EdgeInsets.all(20),
      children: [
        TextButton(
          onPressed: busy
              ? null
              : d == null
              ? widget.back
              : () => load(),
          child: Text(d == null ? 'Back to mandate' : 'All documents'),
        ),
        Text(d?.label ?? 'Mandate documents', style: theme.headlineMedium),
        Text('${ws.title} · ${widget.mandate.title}'),
        if (busy) LinearProgressIndicator(value: progress),
        if (transfer != null)
          TextButton(
            onPressed: () => transfer?.cancel(),
            child: const Text('Cancel transfer'),
          ),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        if (d == null) ...[
          if (documents == null && !busy)
            OutlinedButton(onPressed: load, child: const Text('Retry')),
          if (documents?.isEmpty == true)
            const Text('No documents shared or requested.'),
          if (documents?.length == 500)
            const Text(
              'Showing the latest 500 records supplied by the service.',
            ),
          for (final entry in documents ?? <RoomDocument>[])
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(entry.label),
              subtitle: Text(
                '${displayWords(entry.raw["category"])} · ${displayWords(entry.state)}${entry.raw["required"] ? " · Required" : ""}${entry.raw["due_on"] == null ? "" : " · Due ${ClientMandate.date(entry.raw["due_on"])}"}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => setState(() {
                item = entry;
                notice = null;
              }),
            ),
        ] else ...[
          const Divider(),
          Text(
            '${displayWords(d.raw["category"])} · ${displayWords(d.state)} · Revision ${d.revision}',
          ),
          if ((d.raw['reason'] ?? '') != '') Text(d.raw['reason']),
          if ((d.raw['provenance'] ?? '') != '')
            Text('Source · ${d.raw["provenance"]}'),
          if (d.state == 'QUARANTINED')
            const Text(
              'This file is locked. Only a different, scanned copy can be provided.',
            ),
          if (d.canOpen) ...[
            TextField(
              controller: purpose,
              enabled: !busy,
              maxLength: 100,
              decoration: const InputDecoration(
                labelText: 'Reason for opening',
              ),
            ),
            OutlinedButton(
              onPressed: busy ? null : download,
              child: const Text('Download private document'),
            ),
          ],
          if (d.canProvide(widget.mandate)) ...[
            Text(
              d.raw['media_id'] == null
                  ? 'Provide requested document'
                  : 'Provide a new revision',
              style: theme.titleLarge,
            ),
            const Text(
              'PDF, JPEG or PNG up to 15 MB. After scanning, confirm sharing with the appointed professional.',
            ),
            if (status == null) ...[
              OutlinedButton(
                onPressed: busy ? null : choose,
                child: Text(file?.name ?? 'Choose private document'),
              ),
              if (file != null)
                FilledButton(
                  onPressed: busy ? null : upload,
                  child: Text(
                    media == null ? 'Upload for scanning' : 'Resume upload',
                  ),
                ),
            ] else ...[
              Semantics(
                liveRegion: true,
                child: Text('Scan status · ${displayWords(status!)}'),
              ),
              if (status != 'READY')
                OutlinedButton(
                  onPressed: busy ? null : check,
                  child: const Text('Check scan status'),
                )
              else ...[
                TextField(
                  controller: source,
                  enabled: !busy,
                  maxLength: 500,
                  decoration: const InputDecoration(
                    labelText: 'Document source',
                  ),
                ),
                CheckboxListTile(
                  value: consent,
                  onChanged: busy
                      ? null
                      : (v) => setState(() => consent = v == true),
                  title: Text(
                    'I can share this file for ${widget.mandate.title}.',
                  ),
                ),
                FilledButton(
                  onPressed: busy || !consent ? null : share,
                  child: const Text('Share document'),
                ),
              ],
              TextButton(
                onPressed: busy
                    ? null
                    : () => setState(() {
                        file = null;
                        media = null;
                        status = null;
                        consent = false;
                        source.clear();
                        intents.clear();
                      }),
                child: const Text('Choose another file'),
              ),
            ],
          ],
        ],
      ],
    );
  }
}
