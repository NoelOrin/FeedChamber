package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	Post       PostHandler
	Content    ContentHandler
	Tag        TagHandler
	Moderation ModerationHandler
	Space      SpaceHandler
	Draft      DraftHandler
	Revision   RevisionHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		Post:       newPostHandler(d.Post),
		Content:    newContentHandler(d.Content),
		Tag:        newTagHandler(d.Tag),
		Moderation: newModerationHandler(d.Moderation, d.AuditLog),
		Space:      newSpaceHandler(d.Space, d.Trust),
		Draft:      newDraftHandler(d.Draft),
		Revision:   newRevisionHandler(d.Revision),
	}
}
