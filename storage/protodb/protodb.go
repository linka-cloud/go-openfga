// Copyright 2024 Linka Cloud  All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package protodb

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/openfga/pkg/storage"
	"github.com/openfga/openfga/pkg/storage/adapter"
	"github.com/openfga/openfga/pkg/tuple"
	"go.linka.cloud/protodb"
	"go.linka.cloud/protodb/typed"
	"go.linka.cloud/protofilters/filters"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	xstorage "go.linka.cloud/go-openfga/storage"
	pbv1 "go.linka.cloud/go-openfga/storage/protodb/pb/v1"
)

const (
	maxTuplesPerWrite             = 1000
	maxTypesPerAuthorizationModel = 1000
)

var _ storage.OpenFGADatastore = (*pdb)(nil)

func New(ctx context.Context, skipChanges bool, option ...protodb.Option) (xstorage.Datastore, error) {
	db, err := protodb.Open(ctx, option...)
	if err != nil {
		return nil, err
	}
	return newWithClient(ctx, db, false, skipChanges)

}

func NewWithClient(ctx context.Context, db protodb.Client, skipChanges bool) (xstorage.Datastore, error) {
	return newWithClient(ctx, db, true, skipChanges)
}

func newWithClient(ctx context.Context, db protodb.Client, external bool, skipChanges bool) (xstorage.Datastore, error) {
	for _, v := range []proto.Message{&openfgav1.Store{}, &pbv1.Tuple{}, &pbv1.Assertions{}, &pbv1.Change{}} {
		if err := db.Register(ctx, v.ProtoReflect().Descriptor().ParentFile()); err != nil {
			return nil, err
		}
	}
	return &pdb{db: db, external: external, skipChanges: skipChanges}, nil
}

type pdb struct {
	db          protodb.Client
	external    bool
	skipChanges bool
}

// Read(ctx context.Context, store string, filter ReadFilter, options ReadOptions) (TupleIterator, error)
func (p *pdb) Read(ctx context.Context, store string, filter storage.ReadFilter, options storage.ReadOptions) (storage.TupleIterator, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (storage.TupleIterator, error) {
		return tx.Read(ctx, store, filter, options)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadPage(ctx context.Context, store string, filter storage.ReadFilter, opts storage.ReadPageOptions) ([]*openfgav1.Tuple, string, error) {
	return withTx3(ctx, p, func(ctx context.Context, tx *tx) ([]*openfgav1.Tuple, string, error) {
		return tx.ReadPage(ctx, store, filter, opts)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadUserTuple(ctx context.Context, store string, filter storage.ReadUserTupleFilter, options storage.ReadUserTupleOptions) (*openfgav1.Tuple, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (*openfgav1.Tuple, error) {
		return tx.ReadUserTuple(ctx, store, filter, options)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadUsersetTuples(ctx context.Context, store string, filter storage.ReadUsersetTuplesFilter, options storage.ReadUsersetTuplesOptions) (storage.TupleIterator, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (storage.TupleIterator, error) {
		return tx.ReadUsersetTuples(ctx, store, filter, options)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadStartingWithUser(ctx context.Context, store string, filter storage.ReadStartingWithUserFilter, options storage.ReadStartingWithUserOptions) (storage.TupleIterator, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (storage.TupleIterator, error) {
		return tx.ReadStartingWithUser(ctx, store, filter, options)
	}, protodb.WithReadOnly())
}

func (p *pdb) Write(ctx context.Context, store string, d storage.Deletes, w storage.Writes, opts ...storage.TupleWriteOption) error {
	return withTx(ctx, p, func(ctx context.Context, tx *tx) error {
		return tx.Write(ctx, store, d, w, opts...)
	})
}

func (p *pdb) MaxTuplesPerWrite() int {
	return maxTuplesPerWrite
}

func (p *pdb) ReadAuthorizationModel(ctx context.Context, store string, id string) (*openfgav1.AuthorizationModel, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (*openfgav1.AuthorizationModel, error) {
		return tx.ReadAuthorizationModel(ctx, store, id)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadAuthorizationModels(ctx context.Context, store string, opts storage.ReadAuthorizationModelsOptions) (out []*openfgav1.AuthorizationModel, continuation string, err error) {
	return withTx3(ctx, p, func(ctx context.Context, tx *tx) ([]*openfgav1.AuthorizationModel, string, error) {
		return tx.ReadAuthorizationModels(ctx, store, opts)
	}, protodb.WithReadOnly())
}

func (p *pdb) FindLatestAuthorizationModel(ctx context.Context, store string) (*openfgav1.AuthorizationModel, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (*openfgav1.AuthorizationModel, error) {
		return tx.FindLatestAuthorizationModel(ctx, store)
	}, protodb.WithReadOnly())
}

func (p *pdb) MaxTypesPerAuthorizationModel() int {
	return maxTypesPerAuthorizationModel
}

func (p *pdb) WriteAuthorizationModel(ctx context.Context, store string, model *openfgav1.AuthorizationModel) error {
	return withTx(ctx, p, func(ctx context.Context, tx *tx) error {
		return tx.WriteAuthorizationModel(ctx, store, model)
	})
}

func (p *pdb) CreateStore(ctx context.Context, store *openfgav1.Store) (*openfgav1.Store, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (*openfgav1.Store, error) {
		return tx.CreateStore(ctx, store)
	})
}

func (p *pdb) DeleteStore(ctx context.Context, id string) error {
	return withTx(ctx, p, func(ctx context.Context, tx *tx) error {
		return tx.DeleteStore(ctx, id)
	})
}

func (p *pdb) GetStore(ctx context.Context, id string) (*openfgav1.Store, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) (*openfgav1.Store, error) {
		return tx.GetStore(ctx, id)
	}, protodb.WithReadOnly())
}

func (p *pdb) ListStores(ctx context.Context, opts storage.ListStoresOptions) ([]*openfgav1.Store, string, error) {
	return withTx3(ctx, p, func(ctx context.Context, tx *tx) ([]*openfgav1.Store, string, error) {
		return tx.ListStores(ctx, opts)
	}, protodb.WithReadOnly())
}

func (p *pdb) WriteAssertions(ctx context.Context, store, modelID string, assertions []*openfgav1.Assertion) error {
	return withTx(ctx, p, func(ctx context.Context, tx *tx) error {
		return tx.WriteAssertions(ctx, store, modelID, assertions)
	})
}

func (p *pdb) ReadAssertions(ctx context.Context, store, modelID string) ([]*openfgav1.Assertion, error) {
	return withTx2(ctx, p, func(ctx context.Context, tx *tx) ([]*openfgav1.Assertion, error) {
		return tx.ReadAssertions(ctx, store, modelID)
	}, protodb.WithReadOnly())
}

func (p *pdb) ReadChanges(ctx context.Context, store string, filter storage.ReadChangesFilter, opts storage.ReadChangesOptions) ([]*openfgav1.TupleChange, string, error) {
	return withTx3(ctx, p, func(ctx context.Context, tx *tx) ([]*openfgav1.TupleChange, string, error) {
		return tx.ReadChanges(ctx, store, filter, opts)
	}, protodb.WithReadOnly())
}

func (p *pdb) Querier(_ openfgav1.ConsistencyPreference) adapter.Querier {
	return nil
}

func (p *pdb) Close() {
	if p.external {
		p.db.Close()
	}
}

func (p *pdb) Tx(ctx context.Context, opts ...xstorage.TxOption) (xstorage.Tx, error) {
	var o xstorage.TxOptions
	for _, v := range opts {
		v(&o)
	}
	var os []protodb.TxOption
	if o.ReadOnly {
		os = append(os, protodb.WithReadOnly())
	}
	txn, err := p.db.Tx(ctx, os...)
	if err != nil {
		return nil, err
	}
	return &tx{tx: txn}, nil
}

func (p *pdb) WithTx(txn any) xstorage.Tx {
	type typedTxRaw interface {
		Raw() protodb.Tx
	}
	if tt, ok := txn.(typedTxRaw); ok {
		return &tx{tx: tt.Raw()}
	}
	t, ok := txn.(protodb.Tx)
	if !ok {
		panic(fmt.Sprintf("invalid transaction type %T", txn))
	}
	return &tx{tx: t}
}

func (p *pdb) IsReady(ctx context.Context) (storage.ReadinessStatus, error) {
	return storage.ReadinessStatus{IsReady: true}, nil
}

type tx struct {
	mu          sync.Mutex
	tx          protodb.Tx
	skipChanges bool
}

func (t *tx) Unwrap() any {
	return t.tx
}

func (t *tx) MaxTuplesPerWrite() int {
	return maxTuplesPerWrite
}

func (t *tx) MaxTypesPerAuthorizationModel() int {
	return maxTypesPerAuthorizationModel
}

func (t *tx) Read(ctx context.Context, store string, filter storage.ReadFilter, _ storage.ReadOptions) (storage.TupleIterator, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ts, _, err := typed.NewTx[pbv1.Tuple](t.tx).Get(ctx, &pbv1.Tuple{}, protodb.WithFilter(makeFilter(store, filter.User, filter.Relation, filter.Object)))
	if err != nil {
		return nil, err
	}
	return storage.NewStaticTupleIterator(toTuple(ts)), nil
}

func (t *tx) ReadPage(ctx context.Context, store string, filter storage.ReadFilter, opts storage.ReadPageOptions) ([]*openfgav1.Tuple, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, err := parseToken(opts.Pagination.From)
	if err != nil {
		return nil, "", err
	}
	o := []protodb.GetOption{
		protodb.WithPaging(&protodb.Paging{Offset: tk.Offset, Limit: uint64(opts.Pagination.PageSize), Token: tk.Continuation}),
		protodb.WithFilter(makeFilter(store, filter.User, filter.Relation, filter.Object)),
	}
	ts, info, err := typed.NewTx[pbv1.Tuple](t.tx).Get(ctx, &pbv1.Tuple{}, o...)
	if err != nil {
		return nil, "", err
	}
	if !info.HasNext {
		return toTuple(ts), "", nil
	}
	return toTuple(ts), newToken(info.Token, tk.Offset+uint64(len(ts))).String(), nil
}

func (t *tx) ReadUserTuple(ctx context.Context, store string, filter storage.ReadUserTupleFilter, _ storage.ReadUserTupleOptions) (*openfgav1.Tuple, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ts, _, err := typed.NewTx[pbv1.Tuple](t.tx).Get(ctx, &pbv1.Tuple{Key: pbv1.TupleKey(store, &openfgav1.TupleKey{Object: filter.Object, User: filter.User, Relation: filter.Relation})})
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 {
		return nil, storage.ErrNotFound
	}
	return &openfgav1.Tuple{Key: ts[0].TupleKey, Timestamp: ts[0].CreatedAt}, nil
}

func (t *tx) ReadUsersetTuples(ctx context.Context, store string, filter storage.ReadUsersetTuplesFilter, _ storage.ReadUsersetTuplesOptions) (storage.TupleIterator, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	prefix := fmt.Sprintf("%s/%s#%s@", store, filter.Object, filter.Relation)
	var f filters.Builder
	if len(filter.AllowedUserTypeRestrictions) != 0 {
		for _, v := range filter.AllowedUserTypeRestrictions {
			f2 := protodb.Where("key").StringHasPrefix(fmt.Sprintf("%s%s:", prefix, v.Type))
			if v.GetRelation() != "" {
				f2.AndWhere("key").StringHasSuffix(fmt.Sprintf("#%s", v.GetRelation()))
			}
			if f == nil {
				f = f2
			} else {
				f.Or(f2)
			}
		}
	} else {
		f = protodb.Where("key").StringHasPrefix(prefix)
	}
	ts, _, err := typed.NewTx[pbv1.Tuple](t.tx).Get(ctx, &pbv1.Tuple{}, protodb.WithFilter(f))
	if err != nil {
		return nil, err
	}
	return storage.NewStaticTupleIterator(toTuple(ts)), nil
}

func (t *tx) ReadStartingWithUser(ctx context.Context, store string, filter storage.ReadStartingWithUserFilter, _ storage.ReadStartingWithUserOptions) (storage.TupleIterator, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var of []filters.Builder
	if filter.ObjectIDs != nil {
		for _, v := range filter.ObjectIDs.Values() {
			of = append(of, protodb.Where("key").StringHasPrefix(fmt.Sprintf("%s/%s:%s#", store, filter.ObjectType, v)))
		}
	} else {
		of = append(of, protodb.Where("key").StringHasPrefix(fmt.Sprintf("%s/%s:", store, filter.ObjectType)))
	}
	var f filters.Builder
	for _, v := range filter.UserFilter {
		for _, o := range of {
			pf := o.Clone()
			s := fmt.Sprintf("#%s@%s", filter.Relation, v.Object)
			if v.Relation != "" {
				s = fmt.Sprintf("#%s@%s#%s", filter.Relation, v.Object, v.Relation)
			}
			if f == nil {
				f = pf.AndWhere("key").StringHasSuffix(s)
			} else {
				f.Or(pf.AndWhere("key").StringHasSuffix(s))
			}
		}
	}
	ts, _, err := typed.NewTx[pbv1.Tuple](t.tx).Get(ctx, &pbv1.Tuple{}, protodb.WithFilter(f))
	if err != nil {
		return nil, err
	}
	return storage.NewStaticTupleIterator(toTuple(ts)), nil
}

func (t *tx) Write(ctx context.Context, store string, d storage.Deletes, w storage.Writes, opts ...storage.TupleWriteOption) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	var o storage.TupleWriteOptions
	for _, v := range opts {
		v(&o)
	}
	skip := t.skipChanges
	tx := typed.NewTx[pbv1.Tuple](t.tx)
	for _, v := range w {
		t := (&pbv1.Tuple{StoreId: store, TupleKey: v, CreatedAt: timestamppb.Now()}).SetKey()
		got, _, err := tx.Get(ctx, t)
		if err != nil {
			return err
		}
		if len(got) != 0 {
			if o.OnDuplicateInsert == storage.OnDuplicateInsertError {
				return storage.InvalidWriteInputError(v, openfgav1.TupleOperation_TUPLE_OPERATION_WRITE)
			}
			if !proto.Equal(v, got[0].TupleKey) {
				return storage.ErrTransactionalWriteFailed
			}
			continue
		}
		// don't know why the tests want that...
		if t.TupleKey.Condition != nil && v.Condition.Context == nil {
			t.TupleKey.Condition.Context = &structpb.Struct{}
		}
		if _, err := tx.Set(ctx, t); err != nil {
			return err
		}
		if skip {
			continue
		}
		if _, err := tx.Raw().Set(ctx, pbv1.NewWriteChange(store, t)); err != nil {
			return err
		}
	}
	for _, v := range d {
		t := &pbv1.Tuple{Key: pbv1.TupleKey(store, tuple.TupleKeyWithoutConditionToTupleKey(v))}
		got, _, err := tx.Get(ctx, t)
		if err != nil {
			return err
		}
		if len(got) == 0 {
			if o.OnMissingDelete == storage.OnMissingDeleteError {
				return storage.InvalidWriteInputError(v, openfgav1.TupleOperation_TUPLE_OPERATION_DELETE)
			}
			continue
		}
		if err := tx.Delete(ctx, t); err != nil {
			return err
		}
		if skip {
			continue
		}
		got[0].TupleKey.Condition = nil
		if _, err := tx.Raw().Set(ctx, pbv1.NewDeleteChange(store, got[0])); err != nil {
			return err
		}
	}
	return nil
}

func (t *tx) ReadAuthorizationModel(ctx context.Context, store string, id string) (*openfgav1.AuthorizationModel, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tx := typed.NewTx[pbv1.Model](t.tx)
	ms, _, err := tx.Get(ctx, &pbv1.Model{Key: fmt.Sprintf("%s/%s", store, id)})
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, storage.ErrNotFound
	}
	if len(ms[0].Model.TypeDefinitions) == 0 {
		return nil, storage.ErrNotFound
	}
	return ms[0].Model, nil
}

func (t *tx) ReadAuthorizationModels(ctx context.Context, store string, opts storage.ReadAuthorizationModelsOptions) (out []*openfgav1.AuthorizationModel, continuation string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, err := parseToken(opts.Pagination.From)
	if err != nil {
		return nil, "", err
	}
	ms, info, err := typed.NewTx[pbv1.Model](t.tx).Get(ctx, &pbv1.Model{}, protodb.WithFilter(protodb.Where("key").StringHasPrefix(pbv1.ModelPrefix(store))), protodb.WithPaging(&protodb.Paging{Token: tk.Continuation, Offset: tk.Offset, Limit: uint64(opts.Pagination.PageSize)}), protodb.WithReverse())
	if err != nil {
		return nil, "", err
	}
	for _, v := range ms {
		out = append(out, v.Model)
	}
	if !info.HasNext {
		return out, "", nil
	}
	return out, newToken(info.Token, tk.Offset+uint64(len(ms))).String(), nil

}

func (t *tx) FindLatestAuthorizationModel(ctx context.Context, store string) (*openfgav1.AuthorizationModel, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ms, _, err := typed.NewTx[pbv1.Model](t.tx).Get(ctx, &pbv1.Model{}, protodb.WithFilter(protodb.Where("key").StringHasPrefix(pbv1.ModelPrefix(store))), protodb.WithReverse(), protodb.WithOne())
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, storage.ErrNotFound
	}
	return ms[0].Model, nil
}

func (t *tx) WriteAuthorizationModel(ctx context.Context, store string, model *openfgav1.AuthorizationModel) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, err := t.tx.Set(ctx, (&pbv1.Model{StoreId: store, Model: model}).SetKey())
	return err
}

func (t *tx) CreateStore(ctx context.Context, store *openfgav1.Store) (*openfgav1.Store, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tx := typed.NewTx[openfgav1.Store](t.tx)
	ss, _, err := tx.Get(ctx, &openfgav1.Store{Id: store.Id})
	if err != nil {
		return nil, err
	}
	if len(ss) != 0 {
		return nil, storage.ErrCollision
	}
	store.CreatedAt = timestamppb.Now()
	store.UpdatedAt = store.CreatedAt
	return typed.NewTx[openfgav1.Store](tx.Raw()).Set(ctx, store)
}

func (t *tx) DeleteStore(ctx context.Context, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	ss, _, err := t.tx.Get(ctx, &openfgav1.Store{Id: id})
	if err != nil {
		return err
	}
	if len(ss) == 0 {
		return nil
	}
	ts, _, err := t.tx.Get(ctx, &pbv1.Tuple{}, protodb.WithFilter(protodb.Where("key").StringHasPrefix(pbv1.TuplePrefix(id))))
	if err != nil {
		return err
	}
	for _, v := range ts {
		if err := t.tx.Delete(ctx, v); err != nil {
			return err
		}
	}
	cs, _, err := t.tx.Get(ctx, &pbv1.Change{}, protodb.WithFilter(protodb.Where("key").StringHasPrefix(pbv1.TuplePrefix(id))))
	if err != nil {
		return err
	}
	for _, v := range cs {
		if err := t.tx.Delete(ctx, v); err != nil {
			return err
		}
	}
	as, _, err := t.tx.Get(ctx, &pbv1.Assertions{}, protodb.WithFilter(protodb.Where("key").StringHasPrefix(pbv1.TuplePrefix(id))))
	if err != nil {
		return err
	}
	for _, v := range as {
		if err := t.tx.Delete(ctx, v); err != nil {
			return err
		}
	}
	return t.tx.Delete(ctx, &openfgav1.Store{Id: id})
}

func (t *tx) GetStore(ctx context.Context, id string) (*openfgav1.Store, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ss, _, err := typed.NewTx[openfgav1.Store](t.tx).Get(ctx, &openfgav1.Store{Id: id})
	if err != nil {
		return nil, err
	}
	if len(ss) == 0 {
		return nil, storage.ErrNotFound
	}
	return ss[0], nil
}

func (t *tx) ListStores(ctx context.Context, opts storage.ListStoresOptions) ([]*openfgav1.Store, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, err := parseToken(opts.Pagination.From)
	if err != nil {
		return nil, "", err
	}
	var f filters.Builder
	if opts.Name != "" {
		f = protodb.Where("name").StringEquals(opts.Name)
	}
	if len(opts.IDs) != 0 {
		if f != nil {
			f.AndWhere("id").StringIN(opts.IDs...)
		} else {
			f = protodb.Where("id").StringIN(opts.IDs...)
		}
	}
	ss, info, err := typed.NewTx[openfgav1.Store](t.tx).Get(ctx, &openfgav1.Store{}, protodb.WithFilter(f), protodb.WithPaging(&protodb.Paging{
		Offset: tk.Offset,
		Limit:  uint64(opts.Pagination.PageSize),
		Token:  tk.Continuation,
	}))
	if err != nil {
		return nil, "", err
	}
	if !info.HasNext {
		return ss, "", nil
	}
	return ss, newToken(info.Token, tk.Offset+uint64(len(ss))).String(), nil
}

func (t *tx) WriteAssertions(ctx context.Context, store, modelID string, assertions []*openfgav1.Assertion) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, err := t.tx.Set(ctx, (&pbv1.Assertions{StoreId: store, ModelId: modelID, Assertions: assertions}).SetKey())
	return err
}

func (t *tx) ReadAssertions(ctx context.Context, store, modelID string) ([]*openfgav1.Assertion, error) {
	as, _, err := typed.NewTx[pbv1.Assertions](t.tx).Get(ctx, &pbv1.Assertions{Key: pbv1.AssertionsKey(store, modelID)})
	if err != nil {
		return nil, err
	}
	if len(as) == 0 {
		return nil, nil
	}
	return as[0].Assertions, nil
}

func (t *tx) ReadChanges(ctx context.Context, store string, filter storage.ReadChangesFilter, opts storage.ReadChangesOptions) ([]*openfgav1.TupleChange, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := protodb.Where("key").StringHasPrefix(store + "/")
	// we do not set the horizontal offset in the filter because it may change
	if filter.ObjectType != "" {
		f = f.AndWhere("change.tuple_key.object").StringHasPrefix(filter.ObjectType + ":")
	}
	from := store + "/" + opts.Pagination.From
	if opts.Pagination.From != "" {
		if opts.SortDesc {
			f = f.AndWhere("key").StringInf(from)
		} else {
			f = f.AndWhere("key").StringSup(from)
		}
	}
	o := []protodb.GetOption{
		protodb.WithFilter(f),
		protodb.WithPaging(&protodb.Paging{
			Limit: uint64(opts.Pagination.PageSize),
		}),
	}
	if opts.SortDesc {
		o = append(o, protodb.WithReverse())
	}
	cs, _, err := typed.NewTx[pbv1.Change](t.tx).Get(ctx, &pbv1.Change{}, o...)
	if err != nil {
		return nil, "", err
	}
	var (
		out  []*openfgav1.TupleChange
		cont string
	)
	for _, v := range cs {
		if v.Change.Timestamp.AsTime().After(time.Now().Add(-filter.HorizonOffset)) {
			continue
		}
		out = append(out, v.Change)
		cont = strings.Split(v.Key, "/")[1]
		if len(out) == opts.Pagination.PageSize {
			break
		}
	}
	if len(out) == 0 {
		return nil, "", storage.ErrNotFound
	}
	return out, cont, nil
}

func (t *tx) Querier(_ openfgav1.ConsistencyPreference) adapter.Querier {
	return nil
}

func (t *tx) Commit(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tx.Commit(ctx)
}

func (t *tx) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tx.Close()
}

func newToken(continuation string, offset uint64) *token {
	return &token{Offset: offset, Continuation: continuation}
}

type token struct {
	Offset       uint64
	Continuation string
}

func (t *token) String() string {
	return fmt.Sprintf("%d:%s", t.Offset, t.Continuation)
}

func parseToken(t string) (*token, error) {
	if len(t) == 0 {
		return &token{}, nil
	}
	parts := strings.SplitN(t, ":", 2)
	if len(parts) != 2 {
		return nil, storage.ErrInvalidContinuationToken
	}
	offset, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil, storage.ErrInvalidContinuationToken
	}
	return &token{Offset: offset, Continuation: parts[1]}, nil
}

func makeFilter(storeID, user, relation, object string) filters.FieldFilterer {
	var f filters.Builder
	if object != "" {
		if o, id := tuple.SplitObject(object); id != "" {
			prefix := storeID + "/" + o + ":" + id + "#"
			if relation != "" {
				prefix += relation + "@"
			}
			f = protodb.Where("key").StringHasPrefix(prefix)
		} else {
			f = protodb.Where("key").StringHasPrefix(fmt.Sprintf("%s/%s:", storeID, o))
		}
	} else {
		f = protodb.Where("key").StringHasPrefix(fmt.Sprintf("%s/", storeID))
	}
	if user != "" {
		suffix := "@" + user
		if relation != "" {
			suffix = "#" + relation + suffix
		}
		f.AndWhere("key").StringHasSuffix(suffix)
	}
	return f
}

func toTuple(ts []*pbv1.Tuple) []*openfgav1.Tuple {
	var out []*openfgav1.Tuple
	for _, v := range ts {
		out = append(out, &openfgav1.Tuple{Key: v.TupleKey, Timestamp: v.CreatedAt})
	}
	return out
}
