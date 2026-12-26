Screen compare: 5 pairs in 2 views (1920x1080-light, 1920x1080-dark), 0 differences outside the limits.

Different on purpose:

| Pair | Property | Design | Screen | Difference | Why | Views |
| --- | --- | --- | --- | --- | --- | --- |
| head | color | #5a5e65 | #17181b | differs | the element's inherited text colour; every text and icon in it sets its own | 1920x1080-light |
| face | color | #5a5e65 | #17181b | differs | an image has no text | 1920x1080-light |
| face | borderRadius | 19 | 0 | -19 | the face is clipped by its frame, not the image | all |
| status mark | color | #5a5e65 | #17181b | differs | the design's bot is at work (a turning ring); this one is idle | 1920x1080-light |
| status mark | backgroundColor | #ffffff | #25984d | differs | the design's bot is at work (a turning ring); this one is idle | 1920x1080-light |
| name | fontSize | 14 | 15 | +1 | the head's name uses the shared name size, as the app's head does; not changed here | all |
| star | fontWeight | 400 | 500 | +100 | an icon with no text | all |
| star | borderWidth | 0 | 1 | +1 | the button's transparent focus border | all |
| head | color | #9fa2a7 | #edeef0 | differs | the element's inherited text colour; every text and icon in it sets its own | 1920x1080-dark |
| face | color | #9fa2a7 | #edeef0 | differs | an image has no text | 1920x1080-dark |
| status mark | color | #9fa2a7 | #edeef0 | differs | the design's bot is at work (a turning ring); this one is idle | 1920x1080-dark |
| status mark | backgroundColor | #0e0e10 | #53be70 | differs | the design's bot is at work (a turning ring); this one is idle | 1920x1080-dark |
