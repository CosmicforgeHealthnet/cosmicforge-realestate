part of 'owner_operations.dart';

class _PhotoEditor extends StatefulWidget {
  const _PhotoEditor({required this.controls, required this.close});
  final _ListingControls controls;
  final VoidCallback close;
  @override
  State<_PhotoEditor> createState() => _PhotoState();
}

class _PhotoState extends State<_PhotoEditor> {
  _ListingControls get controls => widget.controls;
  OwnerListing get record => controls.record;
  Gateway get api => controls.api;
  late final picked = [...record.media];
  final caption = TextEditingController();
  List<PropertyPhoto>? library;
  PropertyPhoto? remove;
  String? pending, notice;
  Scan? scan;
  CancelToken? transfer;
  double progress = 0;
  bool choosing = false;
  final keys = <String, String>{};
  String key(String value) => keys.putIfAbsent(value, api.newIntent);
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
    caption.dispose();
    super.dispose();
  }

  Future<void> load() async {
    final items = await controls.run((s) => api.propertyPhotos(s, record));
    if (mounted && items != null) {
      setState(() => library = items);
    }
  }

  Future<void> upload() async {
    if (choosing) return;
    setState(() {
      choosing = true;
      notice = null;
    });
    try {
      final file = await pickProof(
        controls.picking,
        () => mounted,
        imagesOnly: true,
      );
      if (file == null || !mounted) return;
      final token = CancelToken();
      controls.cancel(() => token.cancel());
      setState(() {
        progress = 0;
        transfer = token;
      });
      final result = await controls.run(
        (s) => api.uploadPhoto(
          s,
          file,
          key('send:${file.digest}:${file.name}'),
          token,
          (count, size) {
            if (mounted && size > 0) {
              setState(() => progress = (count / size).clamp(0, 1));
            }
          },
        ),
      );
      if (!mounted || result == null) return;
      controls.cancel(null);
      setState(() {
        pending = result;
        transfer = null;
      });
      await check();
    } catch (_) {
      if (mounted) {
        setState(
          () => notice = 'Choose a readable JPEG or PNG of up to 15 MB.',
        );
      }
    } finally {
      if (mounted) {
        controls.cancel(null);
        setState(() {
          choosing = false;
          transfer = null;
        });
      }
    }
  }

  Future<void> check() async {
    final id = pending ?? scan!.id;
    final result = await controls.run(
      (s) => api.checkMedia(
        s,
        id,
        completion: pending == null ? null : key('confirm:$id'),
      ),
    );
    if (mounted && result != null) {
      setState(() {
        scan = result;
        pending = null;
      });
    }
  }

  Future<void> attach() async {
    final text = caption.text.trim();
    if (text.isEmpty) {
      setState(() => notice = 'Describe the photo before attaching it.');
      return;
    }
    final result = await controls.run(
      (s) =>
          api.linkPhoto(s, record, scan!, text, key('link:${scan!.id}:$text')),
    );
    if (!mounted || result == null) return;
    setState(() {
      notice = null;
      scan = null;
      caption.clear();
    });
    await load();
  }

  Future<void> unlink(PropertyPhoto item) async {
    final result = await controls.run(
      (s) => api.unlinkPhoto(s, record, item, key('remove:${item.id}')),
    );
    if (!mounted || result != true) return;
    setState(() => remove = null);
    await load();
  }

  Future<void> save() async {
    final result = await controls.run((s) => api.setPhotos(s, record, picked));
    if (mounted && result != null) {
      controls.updated(result);
    }
  }

  Widget row(PropertyPhoto photo) {
    final index = picked.indexOf(photo.media);
    return Column(
      children: [
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(photo.caption.isEmpty ? photo.media : photo.caption),
          subtitle: Text(
            [
              displayWords(photo.purpose),
              displayWords(photo.status),
              if (index >= 0) index == 0 ? 'Cover' : 'Position ${index + 1}',
            ].join(' · '),
          ),
          value: index >= 0,
          onChanged:
              index < 0 && (picked.length >= 50 || photo.status != 'READY')
              ? null
              : (v) => setState(() {
                  remove = null;
                  if (v == true) {
                    picked.add(photo.media);
                  } else {
                    picked.remove(photo.media);
                  }
                }),
        ),
        if (index > 0)
          TextButton(
            onPressed: () => setState(() {
              picked.remove(photo.media);
              picked.insert(0, photo.media);
            }),
            child: const Text('Make cover'),
          ),
        if (index < 0)
          TextButton(
            onPressed: () => setState(() => remove = photo),
            child: const Text('Unlink from property'),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final ready = library
        ?.where((e) => e.status == 'READY')
        .map((e) => e.media)
        .toSet();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextButton(
          onPressed: widget.close,
          child: const Text('Back to editor'),
        ),
        Text('Listing photos', style: Theme.of(context).textTheme.titleLarge),
        const Text(
          'Only upload images you can publish. Remove private details and location metadata first.',
        ),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        if (transfer != null) LinearProgressIndicator(value: progress),
        if (pending != null)
          OutlinedButton(
            onPressed: check,
            child: const Text('Retry upload confirmation'),
          )
        else if (scan case final item?) ...[
          Text(
            'Photo · ${displayWords(item.status)} / Scan · ${displayWords(item.scan)}',
          ),
          OutlinedButton(
            onPressed: check,
            child: const Text('Check photo status'),
          ),
          if (item.status == 'READY' && item.scan == 'CLEAN') ...[
            TextField(
              controller: caption,
              maxLength: 200,
              decoration: const InputDecoration(labelText: 'Photo caption'),
            ),
            FilledButton(
              onPressed: attach,
              child: const Text('Attach photo to property'),
            ),
          ],
          TextButton(
            onPressed: () => setState(() {
              scan = null;
              caption.clear();
            }),
            child: const Text('Discard selection'),
          ),
        ] else
          OutlinedButton.icon(
            onPressed: choosing ? null : upload,
            icon: const Icon(Icons.add_photo_alternate_outlined),
            label: const Text('Add a property photo'),
          ),
        if (library case final items?) ...[
          const Text(
            'Select the media to include. Your first choice is the cover.',
          ),
          for (final photo in items) row(photo),
          if (remove case final item?) ...[
            Text(
              'Unlink ${item.caption.isEmpty ? item.media : item.caption} from this property? Other listings may depend on it.',
            ),
            FilledButton(
              onPressed: () => unlink(item),
              child: const Text('Confirm unlink'),
            ),
            TextButton(
              onPressed: () => setState(() => remove = null),
              child: const Text('Cancel'),
            ),
          ],
          if (ready != null && !picked.every(ready.contains))
            TextButton(
              onPressed: () =>
                  setState(() => picked.retainWhere(ready.contains)),
              child: const Text('Remove unavailable references from selection'),
            )
          else
            FilledButton(
              onPressed: scan == null && pending == null && remove == null
                  ? save
                  : null,
              child: const Text('Save listing media'),
            ),
        ],
        OutlinedButton(
          onPressed: load,
          child: const Text('Refresh linked photos'),
        ),
      ],
    );
  }
}
